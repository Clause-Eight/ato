package cli

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestNamesNeverPrintAValue plants synthetic values in every name a report can print, runs every command in every
// format, and looks for them in all that is written: stdout, stderr and report files.
func TestNamesNeverPrintAValue(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs files that cannot be opened and names Windows does not allow")
	}
	v := values(t, "ro-cnp", 24)
	next := func() string { s := v[0]; v = v[1:]; return s }
	mail := func(name string) string { return name + "@popescu-familie.ro" }

	unreadable, inFolder, inCode, inTable := next(), next(), next(), next()
	bucket, label, tag, column := next(), next(), next(), next()
	jsonKey, model, field, excluded := next(), next(), next(), next()
	ignored, config, baselineName, mapName := next(), next(), next(), next()
	entry, dto, document, argument := next(), next(), next(), next()
	planted := []string{unreadable, inFolder, inCode, inTable, bucket, label, tag, column, jsonKey, model, field, excluded,
		ignored, config, baselineName, mapName, entry, dto, document, argument}
	for _, m := range []string{"ana", "ion", "eva", "dan", "zoe", "ada", "leo"} {
		planted = append(planted, mail(m), url.QueryEscape(mail(m)))
	}

	dir := folder(t, map[string]string{
		"dosar-" + inFolder + "/plan.txt":     "nothing\n",
		mail("ana") + ".tar.gz":               "not an archive",
		mail("ion") + ".csv.pdf":              "%PDF-1.4",
		mail("eva") + ".bak.json":             "{}\n",
		url.QueryEscape(mail("dan")) + ".txt": "nothing\n",
		"scan-" + document + ".xlsx":          "PK\x03\x04\x00\x00binary",
		"closed-" + unreadable + ".txt":       "nothing\n",
		"closed-" + mail("zoe") + ".txt":      "nothing\n",
		"app.js":                              "log.info(\"x\", user.cnp_" + inCode + ");\nconsole.log(user.email, '" + mail("ada") + "');\n",
		"dump.sql":                            "CREATE TABLE cnp_" + inTable + " (email text, religion text);\nINSERT INTO cnp_" + inTable + " (email) VALUES ('ana.pop@gmail.com');\n",
		"tests/dump.sql":                      "INSERT INTO cnp_" + inTable + " (email) VALUES ('ana.pop@gmail.com');\n",
		"main.tf":                             "resource \"aws_s3_bucket\" \"b_" + label + "\" {\n  bucket = \"cnp-" + bucket + "\"\n  tags = { owner = \"cnp-" + tag + "\" }\n}\n",
		"data.csv":                            "id,cnp_" + column + ",email\n1,x,ana.pop@gmail.com\n",
		"data.jsonl":                          "{\"cnp_" + jsonKey + "\": {\"email\": \"ana.pop@gmail.com\"}}\n",
		"models.py":                           "class Cnp" + "_" + model + "(models.Model):\n    email = models.CharField()\n    religion_cnp_" + field + " = models.CharField()\n",
		"schema.prisma":                       "model cnp_" + dto + " {\n  id Int @id\n  email String\n  religion String\n}\n",
		".gitignore":                          "ignored-*\n",
		"ignored-" + ignored + ".txt":         "nothing\n",
		"export.tar":                          string(tarBytes(t, map[string][]byte{"dosar-" + entry + ".xlsx": []byte("PK\x03\x04\x00\x00")}, "dosar-"+entry+".xlsx")),
		"tests/line\n::error::" + mail("leo"): "email: ana.pop@gmail.com\n",
		"config-" + config + ".toml":          "exclude = [\"old-" + excluded + "/**\"]\n",
		"old-" + excluded + "/a.txt":          "nothing\n",
	})
	git(t, dir, "init", "-q")
	for _, name := range []string{"closed-" + unreadable + ".txt", "closed-" + mail("zoe") + ".txt"} {
		if err := os.Chmod(filepath.Join(dir, name), 0); err != nil {
			t.Fatal(err)
		}
	}

	check := func(name string, texts ...string) {
		t.Helper()
		for _, text := range texts {
			for _, p := range planted {
				if i := strings.Index(text, p); i >= 0 {
					t.Errorf("%s prints a planted value: …%s…", name, text[max(0, i-60):min(len(text), i+40)])
				}
			}
			if strings.Contains(text, "\n::error::"+"•") {
				t.Errorf("%s: a file name starts a line of its own", name)
			}
		}
	}
	exec := func(args ...string) string {
		t.Helper()
		_, out, errOut := run(append(args, dir)...)
		name := strings.Join(args[:min(3, len(args))], " ")
		if len(out)+len(errOut) < 100 {
			t.Errorf("%s printed nothing to check: %q %q", name, out, errOut)
		}
		check(name, out, errOut)
		return out
	}
	settings := filepath.Join(dir, "config-"+config+".toml")
	for _, format := range []string{"text", "json", "sarif", "github", "codequality", "html"} {
		exec("scan", "--format", format, "--config", settings, "--all", "--min-confidence", "low")
		exec("scan", "--format", format, "--no-git", "--min-confidence", "low")
	}
	for _, format := range []string{"json", "csv", "html"} {
		exec("inventory", "--format", format, "--config", settings)
	}
	saved := filepath.Join(t.TempDir(), "map-"+mapName+".json")
	if err := os.WriteFile(saved, []byte(exec("map", "--format", "json")), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"markdown", "json", "html"} {
		exec("map", "--format", format, "--config", settings)
		exec("map", "--format", format, "--diff", saved)
	}
	exec("fix", "--dry-run", "--all", "--min-confidence", "low")
	exec("baseline", "--baseline", filepath.Join(t.TempDir(), "base-"+baselineName+".json"))
	exec("fix", "--all")

	for _, args := range [][]string{
		{"scan", mail("ana") + ".txt"}, {"scan", "/tmp/none/" + argument}, {"scan", "--config", mail("ion"), dir},
		{"scan", "--baseline", mail("ion"), dir}, {"scan", "--format", mail("ion"), dir}, {"scan", "--countries", mail("ion"), dir},
		{"scan", "--output", "/tmp/none/" + mail("ion"), dir}, {"map", "--diff", mail("ion"), dir}, {"scan", "--image", mail("ion")},
		{mail("ana")}, {"scan", "--" + mail("ana"), dir}, {"baseline", "--baseline", "/tmp/none/" + mail("ana"), dir},
	} {
		_, out, errOut := run(args...)
		if errOut == "" {
			t.Errorf("%s: no error", args[0])
		}
		check("the error of "+args[0], out, errOut)
	}
}

func TestPersonalNumbersInFileNamesAreFound(t *testing.T) {
	for _, first := range []string{"1", "2", "5", "6"} {
		cnp := ""
		for _, v := range values(t, "ro-cnp", 200) {
			if strings.HasPrefix(v, first) {
				cnp = v
				break
			}
		}
		if cnp == "" {
			t.Fatalf("no value starts with %s", first)
		}
		dir := folder(t, map[string]string{"dosar-" + cnp + ".txt": "nothing\n"})
		code, out, _ := run("scan", "--no-git", dir)
		expect(t, "a personal number starting with "+first, ExitFindings, code, out, "in the name of the file")
	}
}

// TestHiddenFindingsSayWhatTheyAre: a count of findings that are not listed names health data and national numbers.
func TestHiddenFindingsSayWhatTheyAre(t *testing.T) {
	lines := ""
	for _, f := range []string{"email", "phone", "address", "diagnosis", "cnp"} {
		lines += "logger.info(\"x\", user." + f + ")\n"
	}
	dir := folder(t, map[string]string{"app.py": lines})
	_, out, _ := run("scan", "--no-git", "--min-confidence", "low", dir)
	if !strings.Contains(out, "more in this file, with health data and national numbers among them") {
		t.Errorf("the short list hides what is left out:\n%s", out)
	}
	low := folder(t, map[string]string{"a.txt": "ref " + values(t, "pl-pesel", 1)[0] + "\n"})
	_, out, _ = run("scan", "--no-git", "--min-confidence", "high", low)
	if !strings.Contains(out, "below high confidence, with national numbers among them") {
		t.Errorf("the settings hide what is left out:\n%s", out)
	}
}

// TestSeparatorsInFileNames: in the name of a file _ - and . separate a value from what is beside it.
func TestSeparatorsInFileNames(t *testing.T) {
	cnp := values(t, "ro-cnp", 1)[0]
	for name, value := range map[string]string{
		"ana.pop@popescu-familie.ro-2026-01-05.pdf": "ana.pop@", "ana.pop@popescu-familie.ro_2026.csv": "ana.pop@", "ana.pop@popescu-familie.ro.2026-01-05.pdf": "ana.pop@",
		cnp + ".1.txt": cnp, "1." + cnp + ".txt": cnp, "order_" + cnp + ".txt": cnp, "invoice-" + cnp + "-2.pdf": cnp, "-" + cnp + ".txt": cnp,
		"2026-01-05." + cnp + ".2.txt": cnp, "scan." + cnp + "_final.pdf": cnp, "transaction." + cnp: cnp,
	} {
		dir := folder(t, map[string]string{name: "nothing\n"})
		for _, format := range []string{"text", "json"} {
			code, out, _ := run("scan", "--no-git", "--allow-partial", "--format", format, dir)
			expect(t, name, ExitFindings, code, out, "in the name of the file")
			if strings.Contains(out, value) {
				t.Errorf("%s: %s prints the value", name, format)
			}
		}
	}
	for _, name := range []string{"app-1.2.3456789.jar", "data-7.6971174701310497.txt", "2026.01.05.123456.log", "lib@2.1.0-beta.tgz.txt", "icon@2x-dark.png"} {
		code, out, _ := run("scan", "--no-git", folder(t, map[string]string{name: "nothing\n"}))
		if code == ExitFindings {
			t.Errorf("%s: %s", name, out)
		}
	}
}
