package recipients

import "testing"

// TestDependencyNamesWithExtrasAndUnderscores: Sentry was missed in pyproject.toml, where the name carries extras and
// a version, and as an import, where the package has another spelling than the distribution.
func TestDependencyNamesWithExtrasAndUnderscores(t *testing.T) {
	for _, c := range []struct{ file, body string }{
		{"pyproject.toml", "dependencies = [\n    \"sentry-sdk[fastapi]<2.0.0,>=1.40.6\",\n]\n"},
		{"setup.py", "install_requires=['sentry_sdk[flask]>=1.0']\n"},
		{"requirements.txt", "sentry-sdk[fastapi]==2.1\n"},
		{"app/main.py", "import sentry_sdk\n"},
		{"app/main.py", "from sentry_sdk.integrations.fastapi import FastApiIntegration\n"},
	} {
		uses := Find(c.file, []byte(c.body))
		if len(uses) != 1 || uses[0].Name != "Sentry" {
			t.Errorf("%s %q: %+v", c.file, c.body, uses)
		}
	}
}
