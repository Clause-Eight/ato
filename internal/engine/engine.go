// Package engine runs detectors over files and turns matches into findings.
package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Clause-Eight/ato/v2/internal/detectors"
	"github.com/Clause-Eight/ato/v2/internal/domain"
	"github.com/Clause-Eight/ato/v2/internal/infra"
	"github.com/Clause-Eight/ato/v2/internal/lifecycle"
	"github.com/Clause-Eight/ato/v2/internal/recipients"
	"github.com/Clause-Eight/ato/v2/internal/schema"
	"github.com/Clause-Eight/ato/v2/internal/walk"
)

// Request describes one scan of a folder, file or saved container image. SpecialCategories reports schema
// fields holding GDPR Art. 9 data as findings; Inventory collects every personal-data field from schemas,
// models and data file headers. MaxRows caps the rows read from each data file; 0 reads them all.
// Recipients collects the third-party services the code names; Sinks reports log, error-tracker and analytics
// calls that are passed personal data.
type Request struct {
	Root              string
	Walk              walk.Options
	Detectors         []detectors.Detector
	Workers           int
	SpecialCategories bool
	Inventory         bool
	MaxRows           int
	Sinks             bool
	Recipients        bool
	// Lifecycle collects how each store of personal data is erased and expired; ErasureFindings and
	// RetentionFindings report stores without either.
	Lifecycle         bool
	ErasureFindings   bool
	RetentionFindings bool
	// Infra names the checks on Terraform data stores to report, such as tf-unencrypted.
	Infra []string
	// Files names the file-level detectors to run, such as database-dump (ADR 13).
	Files []string
	// ModelsUnread lists the models in formats ATO recognises and does not read as not read, for reports built from
	// models: the inventory and the data map.
	ModelsUnread bool
	// Records names the checks on records holding Art. 9 data to run, such as hl7-patient.
	Records []string
}

func (r Request) infra() bool { return r.Inventory || r.Lifecycle || len(r.Infra) > 0 }
func (r Request) fields() bool {
	return r.SpecialCategories || r.Inventory || r.Lifecycle || len(r.Infra) > 0
}

// Result is what a scan found, sorted by path, line and column.
type Result struct {
	Findings   []domain.Finding
	Inventory  []domain.InventoryEntry
	Recipients []domain.RecipientUse
	Lifecycle  []domain.StoreLifecycle
	// Stores are the data stores declared in Terraform, set with Inventory or Lifecycle.
	Stores  []domain.Store
	Summary domain.Summary
}

// fileResult is one scanned file or archive entry. Layer and name place an image entry for Shadowed. notRead is
// set for a file whose metadata was read but whose content was not: it is listed as not read, not as scanned.
type fileResult struct {
	rel      string
	notRead  *domain.Skipped
	findings []domain.Finding
	entries  []domain.InventoryEntry
	sampled  *domain.Skipped
	uses     []domain.RecipientUse
	evidence []lifecycle.Evidence
	tf       *infra.File
	// model is set for a model in a format ATO does not read; schema when fields were read from a schema or model.
	model  *domain.Skipped
	schema bool
	layer  int
	name   string
}

// batch is what one job scanned: a file, every entry of an archive, or an image layer.
type batch struct {
	files      []fileResult
	skipped    []domain.Skipped
	unreadable []domain.Skipped
}

// add records the outcome of scanning one file. A file stopped by an archive limit keeps what was found.
func (b *batch) add(rel string, fr fileResult, skip *domain.Skipped, err error) {
	switch {
	case err != nil && !walk.IsLimit(err):
		b.unreadable = append(b.unreadable, domain.Skipped{Path: rel, Reason: walk.Reason(err)})
	case skip != nil:
		b.skipped = append(b.skipped, *skip)
	default:
		fr.rel = rel
		if fr.notRead != nil {
			b.skipped = append(b.skipped, *fr.notRead)
		}
		b.files = append(b.files, fr)
	}
}

// Scan lists files, scans them in parallel and returns sorted findings.
func Scan(req Request) (Result, error) {
	list, err := walk.List(req.Root, req.Walk)
	if err != nil {
		return Result{}, err
	}
	batches := parallel(len(list.Files), req.Workers, func(i int) batch { return scanFile(list.Files[i], req) })
	batches = append(batches, batch{skipped: list.Skipped, unreadable: list.Unreadable})
	res := fold(batches, req)
	res.Summary.LeftOut = list.LeftOut
	return res, nil
}

// ScanImage scans a container image saved with `docker save`, layer by layer in parallel. A file deleted or
// replaced by a later layer is still reported, since it is still in the image, and the finding says so.
func ScanImage(req Request) (Result, error) {
	img, err := walk.OpenImage(req.Root, req.Walk)
	if err != nil {
		return Result{}, err
	}
	defer img.Close()
	batches := parallel(len(img.Layers)+len(img.Configs), req.Workers, func(i int) batch {
		if i >= len(img.Layers) {
			return scanImageConfig(img, img.Configs[i-len(img.Layers)], req)
		}
		return scanLayer(img, i, req)
	})
	for _, b := range batches {
		for _, fr := range b.files {
			if fr.layer < 0 {
				continue
			}
			if why := img.Shadowed(fr.layer, fr.name); why != "" {
				for k := range fr.findings {
					fr.findings[k].Reasons = append(fr.findings[k].Reasons, why)
				}
			}
		}
	}
	return fold(batches, req), nil
}

func scanImageConfig(img *walk.Image, name string, req Request) batch {
	var b batch
	_ = img.VisitConfig(name, func(e walk.Entry, r io.Reader) error {
		fr, skip, err := scanContent(e.Rel, r, req)
		fr.layer = -1
		b.add(e.Rel, fr, skip, err)
		return nil
	})
	return b
}

func scanLayer(img *walk.Image, i int, req Request) batch {
	var b batch
	prefix := img.Rel + "!/" + img.Layers[i].ID + "/"
	out := img.VisitLayer(i, func(e walk.Entry, r io.Reader) error {
		fr, skip, err := scanContent(e.Rel, r, req)
		fr.layer = i
		fr.name, _, _ = strings.Cut(strings.TrimPrefix(e.Rel, prefix), "!/")
		b.add(e.Rel, fr, skip, err)
		return err
	})
	b.skipped = append(b.skipped, out.Skipped...)
	b.unreadable = append(b.unreadable, out.Unreadable...)
	return b
}

// parallel runs n jobs on the workers and returns their batches in job order.
func parallel(n, workers int, job func(int) batch) []batch {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	out := make([]batch, n)
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, max(n, 1)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				out[i] = job(i)
			}
		}()
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

func fold(batches []batch, req Request) Result {
	var res Result
	var names []string
	var entries []domain.InventoryEntry
	var evidence []lifecycle.Evidence
	var tfFiles []*infra.File
	for _, b := range batches {
		res.Summary.FilesSkipped = append(res.Summary.FilesSkipped, b.skipped...)
		res.Summary.Unreadable = append(res.Summary.Unreadable, b.unreadable...)
		if req.file(IDScanDetector) {
			res.Findings = append(res.Findings, idScanFindings(b)...)
		}
		for _, k := range append(append([]domain.Skipped{}, b.skipped...), b.unreadable...) {
			names = append(names, k.Path)
		}
		for _, fr := range b.files {
			names = append(names, fr.rel)
			if fr.notRead == nil {
				res.Summary.FilesScanned++
			}
			res.Findings = append(res.Findings, fr.findings...)
			entries = append(entries, fr.entries...)
			res.Recipients = append(res.Recipients, fr.uses...)
			evidence = append(evidence, fr.evidence...)
			if fr.tf != nil {
				tfFiles = append(tfFiles, fr.tf)
			}
			if fr.model != nil {
				res.Summary.FilesSkipped = append(res.Summary.FilesSkipped, *fr.model)
			}
			if fr.schema {
				res.Summary.Schemas++
			}
			if fr.sampled != nil {
				res.Summary.Sampled = append(res.Summary.Sampled, *fr.sampled)
			}
		}
	}
	sortInventory(entries)
	if req.Inventory {
		res.Inventory = entries
	}
	if len(tfFiles) > 0 {
		stores := infra.Stores(tfFiles)
		linkStores(stores, entries)
		applyExpiry(stores, evidence)
		res.Findings = append(res.Findings, storeFindings(stores, req.Infra, tfFiles)...)
		if req.Inventory || req.Lifecycle {
			res.Stores = stores
		}
	}
	if req.Lifecycle {
		res.Lifecycle = assessLifecycle(entries, evidence)
		res.Findings = append(res.Findings, lifecycleFindings(entries, res.Lifecycle, req)...)
	}
	res.Findings = append(res.Findings, nameFindings(names, req.Detectors)...)
	sortFindings(res.Findings)
	sortRecipients(res.Recipients)
	sortSkipped(res.Summary.FilesSkipped)
	sortSkipped(res.Summary.Unreadable)
	sortSkipped(res.Summary.Sampled)
	return res
}

// scanFile scans one listed file, or every entry of an archive.
func scanFile(f walk.File, req Request) batch {
	var b batch
	fh, err := walk.Open(f)
	if err != nil {
		b.add(f.Rel, fileResult{}, nil, err)
		return b
	}
	defer fh.Close()
	r := bufio.NewReaderSize(fh, 64<<10)
	if !walk.IsArchive(f.Rel) && !walk.ArchiveContent(r) {
		fr, skip, err := scanContent(f.Rel, r, req)
		b.add(f.Rel, fr, skip, err)
		return b
	}
	out, err := walk.VisitArchive(f.Rel, r, req.Walk, func(e walk.Entry, r io.Reader) error {
		fr, skip, err := scanContent(e.Rel, r, req)
		b.add(e.Rel, fr, skip, err)
		return err
	})
	if err != nil {
		b.add(f.Rel, fileResult{}, nil, err)
	}
	b.skipped = append(b.skipped, out.Skipped...)
	b.unreadable = append(b.unreadable, out.Unreadable...)
	return b
}

// scanContent scans one file's content: data files by column, schemas and models also for their fields, other
// text line by line. Binary content is skipped.
func scanContent(rel string, content io.Reader, req Request) (fileResult, *domain.Skipped, error) {
	r := bufio.NewReaderSize(content, 64<<10)
	head, _ := r.Peek(headSize)
	if appleDouble(rel, head) {
		return fileResult{}, &domain.Skipped{Path: rel, Reason: "file attributes added by macOS"}, nil
	}
	if format := binaryFormat(rel, head, req); format != "" {
		return scanBinary(format, rel, r, req)
	}
	r, ok := readable(r)
	switch {
	case ok:
	case walk.Unopened(rel) || bytes.HasPrefix(head, []byte("%PDF-")):
		return fileResult{}, &domain.Skipped{Path: rel, Reason: notOpened, NotRead: true}, nil
	case textName(rel):
		return fileResult{}, &domain.Skipped{Path: rel, Reason: "its content is not text ATO can read", NotRead: true}, nil
	default:
		return fileResult{}, &domain.Skipped{Path: rel, Reason: "binary"}, nil
	}
	wantFields := req.fields()
	if req.infra() && infra.Candidate(rel) {
		data, err := io.ReadAll(r)
		if err != nil {
			return fileResult{}, nil, fmt.Errorf("read error: %w", err)
		}
		tr, err := scanText(rel, bytes.NewReader(data), req.Detectors, textOptions{sinks: req.Sinks, records: req.Records})
		return fileResult{findings: tr.all(req), tf: infra.Parse(rel, data)}, nil, err
	}
	if walk.DataKind(rel) != "" {
		tr, err := scanText(rel, r, req.Detectors, textOptions{maxRows: req.MaxRows, records: req.Records})
		fr := fileResult{findings: tr.all(req)}
		if tr.sampled {
			fr.sampled = &domain.Skipped{Path: rel, Reason: rowsRead(req.MaxRows), NotRead: true}
		}
		if wantFields {
			fr.entries, fr.schema = classifyFields(tr.fields), len(tr.fields) > 0
			if req.SpecialCategories {
				fr.findings = append(fr.findings, specialFindings(fr.entries, nil)...)
			}
		}
		return fr, nil, err
	}
	wantSchema := wantFields && schema.Candidate(rel)
	wantRecipients := req.Recipients && recipients.Candidate(rel)
	wantLifecycle := req.Lifecycle && lifecycle.Candidate(rel)
	// store-level expiry in the code (a DynamoDB time to live, Redis key expiry) can give a Terraform store its
	// retention limit, so it is read whenever stores are.
	wantExpiry := !req.Lifecycle && req.infra() && lifecycle.Candidate(rel)
	if !wantSchema && !wantRecipients && !wantLifecycle && !wantExpiry {
		tr, err := scanText(rel, r, req.Detectors, textOptions{sinks: req.Sinks, records: req.Records})
		return fileResult{findings: tr.all(req)}, nil, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return fileResult{}, nil, fmt.Errorf("read error: %w", err)
	}
	tr, err := scanText(rel, bytes.NewReader(data), req.Detectors, textOptions{sinks: req.Sinks, records: req.Records})
	fr := fileResult{findings: tr.all(req)}
	if wantSchema {
		fields := schema.Fields(rel, data)
		fr.entries, fr.schema = classifyFields(fields), len(fields) > 0
		if format := schema.Unread(rel, data); format != "" && req.ModelsUnread {
			fr.model = &domain.Skipped{Path: rel, Reason: format + ", which ATO does not read", NotRead: true}
		}
		if req.SpecialCategories {
			fr.findings = append(fr.findings, specialFindings(fr.entries, splitLines(data))...)
		}
	}
	if wantRecipients {
		fr.uses = recipients.Find(rel, data)
		for i := range fr.uses {
			fr.uses[i].TestPath = IsTestPath(rel)
		}
	}
	if wantLifecycle {
		fr.evidence = lifecycle.Find(rel, data)
	} else if wantExpiry {
		fr.evidence = lifecycle.FindExpiry(rel, data)
	}
	return fr, nil, err
}

// appleDouble reports whether a file holds the attributes of the file it is named after, as macOS writes them beside it
// in archives and on foreign disks: ._name, starting with the format's own mark. Another file named so is read.
func appleDouble(rel string, head []byte) bool {
	return strings.HasPrefix(path.Base(rel), "._") && bytes.HasPrefix(head, []byte{0x00, 0x05, 0x16, 0x07})
}

func rowsRead(n int) string {
	if n == 1 {
		return "only the first row was read (max_rows)"
	}
	return fmt.Sprintf("only the first %d rows were read (max_rows)", n)
}

// ScanReader scans text line by line. path is used for locations, for recognising test folders and for
// reading data files and SQL dumps by column.
func ScanReader(path string, r io.Reader, dets []detectors.Detector) ([]domain.Finding, error) {
	tr, err := scanText(path, r, dets, textOptions{})
	return tr.findings, err
}

type textResult struct {
	findings []domain.Finding
	fields   []domain.Field
	sampled  bool
	dump     []domain.Finding
}

// all is the findings of a text file, with the database-dump findings when that detector is on.
func (tr textResult) all(req Request) []domain.Finding {
	if !req.file(DumpDetector) {
		return tr.findings
	}
	return append(tr.findings, tr.dump...)
}

// textOptions are the checks scanText runs besides the detectors. With maxRows above zero it stops after that
// many data rows and reports the file as sampled when more followed. sinks looks for log and telemetry calls;
// records names the checks on records holding Art. 9 data.
type textOptions struct {
	maxRows int
	sinks   bool
	records []string
}

// scanText scans lines, split into columns where the format has them.
func scanText(path string, r io.Reader, dets []detectors.Detector, opt textOptions) (textResult, error) {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReaderSize(r, 64<<10)
	}
	var res textResult
	sp := splitterFor(path, dets)
	ctx := lineContext{path: path, testPath: IsTestPath(path)}
	var calls *sinkScanner
	if opt.sinks {
		calls = newSinkScanner(path)
	}
	recs := newRecordScanner(path, opt.records)
	lines := &lineReader{r: br}
	// seam is the end of the piece before, for a value that lies across the cut.
	rows, continued, above, seam := 0, false, "", ""
	for lineNo := 1; ; {
		line, more, err := lines.next()
		if len(line) > 0 || err == nil {
			if !continued && opt.maxRows > 0 && rows >= opt.maxRows && strings.TrimSpace(line) != "" {
				res.sampled = true
				break
			}
			ctx.line, ctx.number, ctx.segments = line, lineNo, nil
			if sp != nil && (!continued || sp.resume()) {
				var row bool
				ctx.segments, row = sp.split(line, lineNo)
				if row && !continued {
					rows++
				}
			}
			ctx.tail = ""
			if more && !continued {
				ctx.tail = string(lines.carry[:maxLine-len(line)])
			}
			fs := scanLine(ctx, dets)
			if calls != nil {
				fs = append(fs, calls.line(ctx)...)
			}
			for i := range fs {
				fs[i].Location.Column += ctx.columns
				fs[i].Span.Start += ctx.offset
				fs[i].Span.End += ctx.offset
			}
			if continued {
				if over := acrossCut(ctx, seam, dets, &above); len(over) > 0 {
					res.findings, fs = withoutParts(res.findings, over), append(over, withoutParts(fs, over)...)
				}
			}
			res.findings = append(res.findings, fs...)
			if recs != nil {
				res.findings = append(res.findings, recs.line(ctx)...)
			}
			if !continued {
				above = ctx.previous
			}
			ctx.previous = line[max(0, len(line)-previousBytes(more)):]
			if len(ctx.above) == recordLines {
				ctx.above = append(ctx.above[:0], ctx.above[1:]...)
			}
			ctx.above = append(ctx.above, line[max(0, len(line)-aboveBytes):])
		}
		if continued = more; more {
			seam = line[runeStart(line, len(line)-seamReach):]
			ctx.offset += len(line)
			ctx.columns += utf8.RuneCountInString(line)
			ctx.ignoreAbove = &above
		} else {
			ctx.offset, ctx.columns, ctx.ignoreAbove = 0, 0, nil
			lineNo++
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if sp != nil {
				res.fields = sp.fields()
			}
			return res, fmt.Errorf("read error at line %d: %w", ctx.number, err)
		}
	}
	if sp != nil {
		res.fields = sp.fields()
	}
	if sd, ok := sp.(*sqlDump); ok {
		res.dump = dumpFindings(path, sd)
	}
	if recs != nil {
		res.findings = append(res.findings, recs.end()...)
	}
	return res, nil
}

// previousBytes is how much of a line is kept as the line before the next one: all of it, or, between the pieces of
// one line, enough for a keyword just before the cut.
func previousBytes(more bool) int {
	if more {
		return 256
	}
	return maxLine
}

// seamReach is how much text on each side of a cut is read again as one: longer than any value written with separators,
// since a cut never falls inside a word.
const seamReach = 4 << 10

// acrossCut finds the values that lie across the cut between two pieces of a line: before is the end of the first piece,
// ctx the second.
func acrossCut(ctx lineContext, before string, dets []detectors.Detector, ignoreAbove *string) []domain.Finding {
	after := ctx.line[:runeStart(ctx.line, min(len(ctx.line), seamReach))]
	joined := lineContext{path: ctx.path, testPath: ctx.testPath, number: ctx.number, line: before + after, above: ctx.above, ignoreAbove: ignoreAbove}
	var out []domain.Finding
	for _, f := range scanLine(joined, dets) {
		if f.Span.Start >= len(before) || f.Span.End <= len(before) {
			continue
		}
		f.Location.Column += ctx.columns - utf8.RuneCountInString(before)
		f.Span.Start += ctx.offset - len(before)
		f.Span.End += ctx.offset - len(before)
		out = append(out, f)
	}
	return out
}

// withoutParts drops the values that are a part of one found across a cut. Only the last findings can be.
func withoutParts(fs, over []domain.Finding) []domain.Finding {
	return slices.DeleteFunc(fs, func(f domain.Finding) bool {
		return f.Kind == domain.KindValue && slices.ContainsFunc(over, func(o domain.Finding) bool {
			return f.Location.Line == o.Location.Line && f.Span.Start < o.Span.End && o.Span.Start < f.Span.End
		})
	})
}

// runeStart is the first character boundary at or after i.
func runeStart(s string, i int) int {
	for i = max(i, 0); i < len(s) && !utf8.RuneStart(s[i]); i++ {
	}
	return i
}

func sortFindings(fs []domain.Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i].Location, fs[j].Location
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return fs[i].Detector < fs[j].Detector
	})
}

func sortSkipped(s []domain.Skipped) {
	sort.Slice(s, func(i, j int) bool { return s[i].Path < s[j].Path })
}

func sortRecipients(us []domain.RecipientUse) {
	sort.SliceStable(us, func(i, j int) bool {
		a, b := us[i].Location, us[j].Location
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return us[i].Name < us[j].Name
	})
}

// ScanStream scans what is read from r as one file called name, opening it when it is an archive.
func ScanStream(name string, r io.Reader, req Request) (Result, error) {
	var b batch
	br := bufio.NewReaderSize(r, 64<<10)
	if walk.ArchiveContent(br) {
		out, err := walk.VisitArchive(name, br, req.Walk, func(e walk.Entry, r io.Reader) error {
			fr, skip, err := scanContent(e.Rel, r, req)
			b.add(e.Rel, fr, skip, err)
			return err
		})
		if err != nil {
			return Result{}, err
		}
		b.skipped, b.unreadable = append(b.skipped, out.Skipped...), append(b.unreadable, out.Unreadable...)
	} else {
		fr, skip, err := scanContent(name, br, req)
		b.add(name, fr, skip, err)
	}
	return fold([]batch{b}, req), nil
}

// ScanText scans text line by line for values and, when sinks is set and path names source code, for log and
// telemetry calls that are passed personal data.
func ScanText(path string, r io.Reader, dets []detectors.Detector, sinks bool) ([]domain.Finding, error) {
	tr, err := scanText(path, r, dets, textOptions{sinks: sinks})
	return tr.findings, err
}
