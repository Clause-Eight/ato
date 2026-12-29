package cli

import (
	"encoding/binary"
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Clause-Eight/ato/v2/internal/report"
	"github.com/Clause-Eight/ato/v2/internal/synth"
)

// These tests hold ATO to one rule: a scan that did not look at something says so, in every format, and never
// calls it clean (ADR 8, ADR 17).

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	put(t, dir, files)
	return dir
}

func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func values(t *testing.T, detector string, n int) []string {
	t.Helper()
	gen, ok := synth.For(detector)
	if !ok {
		t.Fatalf("no generator for %s", detector)
	}
	r := rand.New(rand.NewSource(41))
	out := make([]string, n)
	for i := range out {
		out[i] = gen(r)
	}
	return out
}

func expect(t *testing.T, name string, wantCode, code int, out string, contains ...string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("%s: exit %d, want %d\n%.1500s", name, code, wantCode, out)
	}
	for _, c := range contains {
		if !strings.Contains(out, c) {
			t.Errorf("%s: the output does not say %q\n%.1500s", name, c, out)
		}
	}
}

func TestValuesPastTheFirstMegabyteOfALineAreFound(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	row := `{"id": "a1b", "plan": "free"}, `
	long := `[` + strings.Repeat(row, 1_300_000/len(row)) + `{"cnp": "` + cnp + `"}]`
	for _, name := range []string{"export.json", "export.jsonl"} {
		dir := folder(t, map[string]string{name: long + "\n"})
		code, doc, out := scanJSON(t, "--no-git", dir)
		if code != ExitFindings || len(doc.Findings) != 1 || doc.Findings[0].Detector != "ro-cnp" {
			t.Errorf("%s: exit %d, %d findings\n%.600s", name, code, len(doc.Findings), out)
		}
	}
}

func utf16File(s string, order binary.AppendByteOrder, bom bool) string {
	var b []byte
	if bom {
		b = order.AppendUint16(b, 0xfeff)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		b = order.AppendUint16(b, u)
	}
	return string(b)
}

func TestUTF16AndStrayNULsAreRead(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	csv := "name,cnp\nx," + cnp + "\n"
	files := map[string]string{
		"be.csv":      utf16File(csv, binary.BigEndian, true),
		"le.csv":      utf16File(csv, binary.LittleEndian, true),
		"no-bom.csv":  utf16File(csv, binary.LittleEndian, false),
		"nul.log":     "service started\nuser\x00 agent\ncnp=" + cnp + "\n",
		"utf8bom.csv": "\ufeff" + csv,
	}
	for name, body := range files {
		dir := folder(t, map[string]string{name: body})
		code, out, _ := run("scan", "--no-git", dir)
		expect(t, name, ExitFindings, code, out, name)
	}
	Stdin = strings.NewReader(files["le.csv"])
	defer func() { Stdin = os.Stdin }()
	code, out, _ := run("scan", "-")
	expect(t, "UTF-16 on stdin", ExitFindings, code, out)
	Stdin = strings.NewReader("%PDF-1.4\x00\x01\x02\x03\x04\x05\x06\x00\x00")
	code, out, _ = run("scan", "-")
	expect(t, "binary on stdin", ExitIncomplete, code, out, "did not read")

	dir := folder(t, map[string]string{"old.log": strings.Repeat("\x00", 9000) + "cnp=" + cnp + "\n"})
	code, out, _ = run("scan", "--no-git", dir)
	expect(t, "a log that starts with NUL bytes", ExitIncomplete, code, out, "old.log")
}

func TestFoldersAndLinksThatAreNotReadAreNamed(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs POSIX permissions")
	}
	cnp := values(t, "ro-cnp", 1)[0]
	outside := folder(t, map[string]string{"real/x.txt": "cnp: " + cnp + "\n"})

	for _, tracked := range []bool{false, true} {
		dir := folder(t, map[string]string{"a.txt": "nothing\n", "closed/x.txt": "cnp: " + cnp + "\n"})
		args := []string{"scan", dir}
		if tracked {
			git(t, dir, "init", "-q")
		} else {
			args = append(args, "--no-git")
		}
		closed := filepath.Join(dir, "closed")
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		code, out, _ := run(args...)
		os.Chmod(closed, 0o755)
		expect(t, "a folder without read permission", ExitIncomplete, code, out, "closed")
	}

	dir := folder(t, map[string]string{"a.txt": "nothing\n"})
	if err := os.Symlink(filepath.Join(outside, "real"), filepath.Join(dir, "shared")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "same.txt")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("scan", "--no-git", dir)
	expect(t, "a link that leaves the folder", ExitIncomplete, code, out, "shared")
	if strings.Contains(out, "did not read all of same.txt") {
		t.Errorf("a link to a scanned file is not unread data:\n%s", out)
	}

	named := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(outside, "real"), named); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"scan", named}, {"scan", "--no-git", named}} {
		code, out, _ = run(args...)
		expect(t, "a linked folder named as the path", ExitFindings, code, out, "x.txt")
	}
}

func TestNestedRepositoriesAndIgnoredFoldersAreNamed(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	dir := folder(t, map[string]string{"a.txt": "nothing\n", "inner/x.txt": "cnp: " + cnp + "\n", ".gitignore": "out/\n", "out/y.txt": "cnp: " + cnp + "\n"})
	git(t, dir, "init", "-q")
	git(t, filepath.Join(dir, "inner"), "init", "-q")
	code, out, _ := run("scan", dir)
	expect(t, "a nested repository", ExitIncomplete, code, out, "inner", "git ignores")
	code, out, _ = run("scan", filepath.Join(dir, "out"))
	expect(t, "a git-ignored folder named as the path", ExitFindings, code, out, "y.txt")
}

func TestMoreFormatsAreOpenedOrNamed(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	for _, ext := range []string{"sqlite3", "db3", "msg", "pst", "dbf", "xlsb", "orc", "tbz2", "txz"} {
		dir := folder(t, map[string]string{"a.txt": "nothing\n", "data." + ext: "\x01\x00\x02\x00\x03\x00\x04\x00"})
		code, out, _ := run("scan", "--no-git", dir)
		expect(t, ext, ExitIncomplete, code, out, "data."+ext)
	}
	line := []byte("cnp: " + cnp + "\n")
	for name, body := range map[string][]byte{
		"log.1":    gzBytes(t, line),
		"data.bin": tarBytes(t, map[string][]byte{"u.txt": line}, "u.txt"),
		"both":     gzBytes(t, tarBytes(t, map[string][]byte{"u.txt": line}, "u.txt")),
	} {
		dir := folder(t, map[string]string{name: string(body)})
		code, out, _ := run("scan", "--no-git", dir)
		expect(t, name, ExitFindings, code, out, name+"!/")
	}
}

func TestNothingScannedIsNotClean(t *testing.T) {
	dir := folder(t, map[string]string{"a.txt": "nothing\n"})
	for _, format := range []string{"text", "github", "html"} {
		code, out, _ := run("scan", "--no-git", "--include", "scr/**", "--format", format, dir)
		expect(t, format, ExitIncomplete, code, out, "Nothing was scanned")
		if strings.Contains(out, "No personal data found") {
			t.Errorf("%s calls an empty scan clean:\n%s", format, out)
		}
	}
	code, out, _ := run("scan", "--no-git", "--allow-partial", "--include", "scr/**", dir)
	expect(t, "--allow-partial", ExitIncomplete, code, out, "Nothing was scanned")
	code, out, errOut := run("scan", "--no-git", "--include", "[", dir)
	expect(t, "an unclosed bracket", ExitUsage, code, out+errOut, "[")
	next := folder(t, map[string]string{"app/[id]/page.tsx": "nothing\n"})
	code, out, _ = run("scan", "--no-git", "--include", "app/[id]/*.tsx", next)
	expect(t, "a folder name with brackets", ExitClean, code, out, "1 file scanned")

	repo := folder(t, map[string]string{"a.txt": "nothing\n"})
	git(t, repo, "init", "-q")
	code, out, _ = run("scan", "--staged", repo)
	expect(t, "a commit with nothing staged", ExitClean, code, out, "Nothing was scanned")
}

func TestIgnoreCommentCoversItsOwnLine(t *testing.T) {
	v := values(t, "ro-cnp", 2)
	code, out, _ := run("scan", "--no-git", folder(t, map[string]string{"a.py": "a = \"" + v[0] + "\"  # ato:ignore sample\ncnp = \"" + v[1] + "\"\n"}))
	expect(t, "a comment after code", ExitFindings, code, out, "2:8", "1 ignored by comment")
	for _, c := range []string{"# ato:ignore sample", "// ato:ignore sample", "/* ato:ignore sample */", "<!-- ato:ignore sample -->", "  {/* ato:ignore sample */}", "-- ato:ignore sample", "# pii-eu:ignore sample"} {
		code, out, _ := run("scan", "--no-git", folder(t, map[string]string{"a.py": c + "\ncnp = \"" + v[1] + "\"\n"}))
		expect(t, c, ExitClean, code, out, "1 ignored by comment")
	}
}

// TestSettingsThatSwitchSomethingOffAreShown: a pull request can add settings that hide findings, so every format
// says which settings were used and what they switched off.
func TestSettingsThatSwitchSomethingOffAreShown(t *testing.T) {
	v := values(t, "ro-cnp", 1)[0]
	dir := folder(t, map[string]string{"a.txt": "cnp: " + v + "\n", "gen/b.txt": "cnp: " + v + "\n",
		".ato.toml": "exclude = [\"gen/\"]\n[detectors]\nro-cnp = false\n"})
	for _, format := range report.Formats() {
		code, out, _ := run("scan", "--no-git", "--format", format, dir)
		expect(t, format, ExitClean, code, out, ".ato.toml", "ro-cnp", "gen/")
	}
	low := folder(t, map[string]string{"a.txt": "x zed.testperson@popescu-familie.ro\n"})
	code, out, _ := run("scan", "--no-git", low)
	expect(t, "a finding below the threshold", ExitClean, code, out, "1 finding below medium confidence")
}

func TestEveryFormatNamesWhatWasNotRead(t *testing.T) {
	dir := folder(t, map[string]string{"a.txt": "nothing\n", "export.xlsx": "PK\x03\x04\x00\x00binary"})
	for _, format := range report.Formats() {
		code, out, _ := run("scan", "--no-git", "--format", format, dir)
		expect(t, format, ExitIncomplete, code, out, "export.xlsx")
	}
	for _, args := range [][]string{{"baseline", "--no-git", dir}, {"fix", "--no-git", dir}, {"map", "--no-git", dir}, {"map", "--no-git", "--format", "html", dir}, {"map", "--no-git", "--format", "json", dir}, {"inventory", "--no-git", dir}, {"inventory", "--no-git", "--format", "html", dir}, {"inventory", "--no-git", "--format", "json", dir}} {
		code, out, errOut := run(args...)
		expect(t, strings.Join(args[:len(args)-1], " "), ExitIncomplete, code, out+errOut, "export.xlsx")
	}
	old := filepath.Join(t.TempDir(), "old.json")
	run("map", "--no-git", "--format", "json", "--output", old, dir)
	for _, format := range []string{"markdown", "html"} {
		code, out, _ := run("map", "--no-git", "--format", format, "--diff", old, dir)
		expect(t, "map --diff as "+format, ExitIncomplete, code, out, "export.xlsx")
	}
}

func TestFoundValuesNeverAppearAsNames(t *testing.T) {
	cnp, other := values(t, "ro-cnp", 2)[0], values(t, "ro-cnp", 2)[1]
	mail := "zed.testperson@popescu-familie.ro"
	cases := map[string]map[string]string{
		"a CSV without a header":    {"users.csv": "Zed Testperson," + mail + ",RO\nAda Nemo,," + other + "\n"},
		"JSON Lines keyed by value": {"users.jsonl": `{"` + cnp + `":{"cnp":"` + other + `"}}` + "\n"},
		"an email as a file name":   {mail + ".txt": "cnp: " + other + "\n"},
		"a CNP as a file name":      {"exports/" + cnp + ".txt": "cnp: " + other + "\n"},
		"a CNP in a pattern":        {"a.txt": "cnp: " + other + "\n", ".ato.toml": "exclude = [\"" + cnp + "/\"]\n"},
		"a CNP as a folder name":    {cnp + "/a.xlsx": "PK\x03\x04\x00\x00", "a.txt": "cnp: " + other + "\n"},
	}
	for name, files := range cases {
		dir := folder(t, files)
		var runs [][]string
		for _, f := range report.Formats() {
			runs = append(runs, []string{"scan", "--no-git", "--format", f, dir})
		}
		for _, f := range report.MapFormats {
			runs = append(runs, []string{"map", "--no-git", "--format", f, dir})
		}
		for _, f := range report.InventoryFormats {
			runs = append(runs, []string{"inventory", "--no-git", "--format", f, dir})
		}
		runs = append(runs, []string{"fix", "--no-git", "--all", "--dry-run", dir})
		for _, args := range runs {
			code, out, errOut := run(args...)
			for _, v := range []string{cnp, other, mail, "Zed Testperson"} {
				if strings.Contains(out+errOut, v) {
					t.Errorf("%s: %s prints a found value\n%.900s", name, strings.Join(args[:len(args)-1], " "), out+errOut)
					break
				}
			}
			if args[0] == "scan" && code != ExitFindings {
				t.Errorf("%s: exit %d", name, code)
			}
		}
	}
	code, out, _ := run("scan", "--no-git", folder(t, map[string]string{"icon@2x.png": "x", "getty@tty1.service": "x", "1609459200000-init.js": "x", "pkg@1.2.3.tgz.txt": "x"}))
	expect(t, "names with an @ or a time", ExitClean, code, out, "No personal data found")
	// The value in a name is a finding of its own.
	dir := folder(t, map[string]string{cnp + ".txt": "nothing\n", mail + ".txt": "nothing\n"})
	code, doc, _ := scanJSON(t, "--no-git", dir)
	if code != ExitFindings || len(doc.Findings) != 2 {
		t.Errorf("values in file names: exit %d, %d findings", code, len(doc.Findings))
	}
	code, out, errOut := run("scan", "--no-git", folder(t, map[string]string{".ato.toml": "\"" + mail + "\" = 1\n"}))
	if code != ExitUsage || strings.Contains(out+errOut, mail) {
		t.Errorf("a settings error prints the value: exit %d %s", code, errOut)
	}
}

func TestMapSaysWhatItRead(t *testing.T) {
	sqlmodel := "from sqlmodel import Field, SQLModel\n\nclass User(SQLModel, table=True):\n    email: str\n    full_name: str\n"
	orm := `<doctrine-mapping><entity name="App\Entity\Customer"><field name="email"/></entity></doctrine-mapping>`
	doctype := `{"doctype": "DocType", "name": "Employee", "fields": [{"fieldname": "date_of_birth"}]}`
	for name, files := range map[string]map[string]string{
		"SQLModel":     {"models.py": sqlmodel},
		"Doctrine XML": {"Customer.orm.xml": orm},
		"DocType":      {"employee.json": doctype},
	} {
		var model string
		for f := range files {
			model = f
		}
		for _, format := range []string{"markdown", "html", "json"} {
			code, out, _ := run("map", "--no-git", "--format", format, folder(t, files))
			expect(t, name+" as "+format, ExitIncomplete, code, out, model)
			if strings.Contains(out, "Nothing needs a decision") || strings.Contains(out, "No personal data, logging") {
				t.Errorf("%s as %s gives an all-clear:\n%s", name, format, out)
			}
		}
	}
	for _, format := range []string{"markdown", "html"} {
		_, out, _ := run("map", "--no-git", "--format", format, folder(t, map[string]string{"a.py": "print(1)\n"}))
		expect(t, "an empty map as "+format, 0, 0, out, "not evidence that there is no personal data", "0 schemas")
	}
}

func TestMapDecisionsAreNotRepeated(t *testing.T) {
	table := func(n string) string { return "CREATE TABLE " + n + " (id int, email text);\n" }
	files := map[string]string{
		"api/schema.sql":       table("customers") + table("suppliers"),
		"api/app.py":           "import stripe\n",
		"web/app.py":           "import stripe\n",
		"tests/test_things.py": "import sentry_sdk\n",
	}
	_, out, _ := run("map", "--no-git", "--format", "html", folder(t, files))
	for title, want := range map[string]int{"<h3>Outside company: Stripe": 1, "<h3>Outside company: Sentry": 0, "how long": 1} {
		if n := strings.Count(out, title); n != want {
			t.Errorf("%q appears %d times, want %d", title, n, want)
		}
	}
	expect(t, "erasure", 0, 0, out, "Not determined")
	if strings.Contains(out, "No code found that erases") || strings.Contains(out, "No code was found that erases") {
		t.Error("the map says there is no erasure code; it can only say that it found none")
	}
	var doc map[string]any
	_, out, _ = run("map", "--no-git", "--format", "json", folder(t, files))
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
}

func TestFileAttributesFromMacOSAreSkipped(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	attributes := append([]byte{0x00, 0x05, 0x16, 0x07, 0x00, 0x02, 0x00, 0x00}, make([]byte, 120)...)
	mac := folder(t, map[string]string{"a.tar": string(tarBytes(t, map[string][]byte{
		"._1.txt": attributes, "1.txt": []byte("nothing\n")}, "._1.txt", "1.txt"))})
	code, out, _ := run("scan", "--no-git", mac)
	expect(t, "an archive made on a Mac", ExitClean, code, out, "1 file scanned")
	if !strings.Contains(out, "1 skipped") {
		t.Errorf("not counted:\n%s", out)
	}

	// Only the name matches: the file is read, or named when it cannot be.
	other := folder(t, map[string]string{"a.tar": string(tarBytes(t, map[string][]byte{
		"._1.txt": []byte("cnp: " + cnp + "\n"), "._2.txt": append([]byte{1}, attributes...)}, "._1.txt", "._2.txt"))})
	code, out, _ = run("scan", "--no-git", other)
	expect(t, "a text file named ._1.txt", ExitFindings, code, out, "._2.txt")
	if !strings.Contains(out, "._1.txt") {
		t.Errorf("not scanned:\n%s", out)
	}
}

func TestMistypedOptionPrintsTheErrorOnly(t *testing.T) {
	code, out, errOut := run("scan", "--formt", "json", ".")
	expect(t, "a mistyped option", ExitUsage, code, out+errOut, "formt")
	if n := strings.Count(errOut, "\n"); n > 2 {
		t.Errorf("%d lines instead of the error:\n%s", n, errOut)
	}
	code, out, errOut = run("scan", "-h")
	expect(t, "-h", ExitClean, code, out+errOut, "Scan flags:")
}

func TestModuleVersion(t *testing.T) {
	for v, want := range map[string]string{"v2.0.2": "2.0.2", "v2.1.0-rc.1": "2.1.0-rc.1", "": "dev", "(devel)": "dev",
		"v2.0.3-0.20261228101112-961b6e1aabbc": "dev", "v2.0.2+dirty": "dev"} {
		if got := moduleVersion(v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}
