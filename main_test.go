package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testVersion         string = "test"
	testExecutable      string = "terraputs-test"
	expectedEmptyOutput string = `## foo

Terraform state outputs.

| Output | Value | Type
| --- | --- | --- |

`
)

func TestMain(m *testing.M) {
	// compile a 'terraputs' for use in running tests
	exe := exec.Command("go", "build", "-ldflags", fmt.Sprintf("-X main.version=%s", testVersion), "-o", testExecutable)
	err := exe.Run()
	if err != nil {
		os.Exit(1)
	}

	m.Run()

	// delete the compiled terraputs
	err = os.Remove(testExecutable)
	if err != nil {
		log.Fatal(err)
	}
}

func TestHelpFlag(t *testing.T) {
	help := []string{
		"-state string",
		stateDesc,
		"-state-file string",
		stateFileDesc,
		"-heading string",
		headingDesc,
		"-output string",
		outputDesc,
		"-template-file string",
		templateFileDesc,
	}

	tests := []struct {
		arg     string
		outputs []string
	}{{
		arg:     "-h",
		outputs: help,
	}, {
		arg:     "-help",
		outputs: help,
	}}

	for _, test := range tests {
		t.Run(fmt.Sprintf("when terraputs is passed '%s'", test.arg), func(t *testing.T) {
			output, err := exec.Command(fmt.Sprintf("./%s", testExecutable), test.arg).CombinedOutput()

			if err != nil {
				t.Errorf("expected '%s' not to error; got '%v'", test.arg, err)
			}

			for _, o := range test.outputs {
				if !strings.Contains(string(output), o) {
					t.Errorf("expected '%s' to include output '%s'; got '%s'", test.arg, o, output)
				}
			}
		})
	}
}

func TestTemplateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.tmpl")
	const report = `{{ .Heading }} / {{ .Description }}
{{ range $name, $output := .Outputs }}{{ $name }}: {{ $output.Value }} / {{ value $output }} / {{ prettyPrint $output }} ({{ dataType $output }})
{{ else }}No outputs
{{ end }}`
	if err := os.WriteFile(path, []byte(report), 0600); err != nil {
		t.Fatal(err)
	}
	const state = `{"format_version":"1.0","values":{"outputs":{
		"count":{"value":3},"secret":{"sensitive":true,"value":["private"]}
	}}}`
	cmd := exec.Command("./"+testExecutable, "-template-file", path, "-state", state,
		"-heading", "Build", "-description", "Preview", "-output", "html")
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	const want = `Build / Preview
count: 3 / 3 / 3 (float64)
secret: sensitive; redacted / sensitive; redacted / sensitive; redacted ([]interface {})
`
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}

	got, err = exec.Command("./"+testExecutable, "-template-file", path, "-state-file", "testdata/nooutputs/show.json").CombinedOutput()
	if err != nil || string(got) != "Outputs / Terraform state outputs.\nNo outputs\n" {
		t.Errorf("empty state: got %q, error %v", got, err)
	}
}

func TestTemplateFileErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.tmpl")
	for _, tc := range []struct{ name, contents, want string }{
		{"missing file", "", "missing.tmpl"},
		{"invalid syntax", "{{ if }}", "missing value for if"},
		{"execution error", "{{ .Unknown }}", "Unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.contents != "" {
				if err := os.WriteFile(path, []byte(tc.contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := exec.Command("./"+testExecutable, "-template-file", path, "-state-file", "testdata/basic/show.json").CombinedOutput()
			if err == nil || !strings.Contains(string(got), tc.want) {
				t.Errorf("got %q, error %v, want failure mentioning %q", got, err, tc.want)
			}
		})
	}
}

func TestVersionArg(t *testing.T) {
	args := []string{
		"version",
		" version ",
		"VERSION",
		"vERsION",
	}

	for _, arg := range args {
		t.Run(fmt.Sprintf("when terraputs is passed '%s'", arg), func(t *testing.T) {
			output, err := exec.Command(fmt.Sprintf("./%s", testExecutable), arg).CombinedOutput()

			if err != nil {
				t.Errorf("expected '%s' not to cause error; got '%v'", arg, err)
			}

			if !strings.Contains(string(output), testVersion) {
				t.Errorf("expected '%s' to output version '%s'; got '%s'", arg, testVersion, output)
			}
		})
	}
}

// These should all be ok and functionally equivalent:
//
//	terraputs -state "$(cat stateFile)"
//	terraputs < stateFile
//	cat stateFile | terraputs
func TestTerraputs(t *testing.T) {
	command := func(cmd string) string {
		return fmt.Sprintf("./%s ", testExecutable) + cmd
	}

	type testCase struct {
		command        string
		expectedError  error
		expectedOutput string
	}

	// Input method variations (stdin, pipe, -state flag)
	tests := []testCase{{
		command:        command("-state $(cat testdata/basic/show.json)"),
		expectedOutput: expectedOutput("Outputs"),
	}, {
		command:        command("< testdata/basic/show.json"),
		expectedOutput: expectedOutput("Outputs"),
	}, {
		command:        fmt.Sprintf("cat testdata/basic/show.json | ./%s", testExecutable),
		expectedOutput: expectedOutput("Outputs"),
	}}

	// Custom heading and description tests
	tests = append(tests, []testCase{{
		command:        command("-state $(cat testdata/basic/show.json) -heading foo"),
		expectedOutput: expectedOutput("foo"),
	}, {
		command:        command(`-state $(cat testdata/basic/show.json) -description "A custom description."`),
		expectedOutput: strings.Replace(expectedOutput("Outputs"), "Terraform state outputs", "A custom description", 1),
	}, {
		command:        command(`-state-file testdata/basic/show.json -description "A custom description." -output html`),
		expectedOutput: strings.Replace(expectedHTMLOutput("Outputs"), "Terraform state outputs", "A custom description", 1),
	}}...)

	// Error cases
	tests = append(tests, []testCase{{
		command:        command(`-state '{"format_version":"1.0","values":{"outputs":{"broken":null}}}'`),
		expectedError:  errors.New("exit status 1"),
		expectedOutput: `output "broken" is null`,
	}, {
		command:        command("-state-file testdata/basic/i-do-not-exist.json -heading foo"),
		expectedError:  errors.New("exit status 1"),
		expectedOutput: "open testdata/basic/i-do-not-exist.json: no such file or directory",
	}, {
		command:        command("-state $(cat testdata/basic/show.json) -state-file testdata/basic/show.json -heading foo"),
		expectedError:  errors.New("exit status 1"),
		expectedOutput: "'-state' and '-state-file' are mutually exclusive; specify just one",
	}, {
		command:        command("-state $(cat testdata/basic/show.json) -output foo"),
		expectedError:  errors.New("exit status 1"),
		expectedOutput: "'foo' is not a supported output format. Supported formats: 'md' (default), 'html'",
	}}...)

	// Version compatibility tests - basic outputs
	for _, dir := range []string{"basic", "basic-1.1.5", "basic-1.14.0"} {
		tests = append(tests, []testCase{{
			command:        command(fmt.Sprintf("-state $(cat testdata/%s/show.json)", dir)),
			expectedOutput: expectedOutput("Outputs"),
		}, {
			command:        command(fmt.Sprintf("-state-file testdata/%s/show.json -heading foo", dir)),
			expectedOutput: expectedOutput("foo"),
		}, {
			command:        command(fmt.Sprintf("-state-file testdata/%s/show.json -heading foo -output html", dir)),
			expectedOutput: expectedHTMLOutput("foo"),
		}}...)
	}

	// Version compatibility tests - empty outputs
	for _, dir := range []string{"nooutputs", "emptyconfig", "emptyconfig-1.1.5", "emptyconfig-1.14.0"} {
		tests = append(tests, []testCase{{
			command:        command(fmt.Sprintf("-state $(cat testdata/%s/show.json) -heading foo", dir)),
			expectedOutput: expectedEmptyOutput,
		}, {
			command:        command(fmt.Sprintf("-state-file testdata/%s/show.json -heading foo", dir)),
			expectedOutput: expectedEmptyOutput,
		}}...)
	}

	for _, test := range tests {
		t.Run(fmt.Sprintf("when terraputs is passed '%q'", test.command), func(t *testing.T) {
			output, err := exec.Command("/bin/sh", "-c", test.command).CombinedOutput()
			if err != nil && test.expectedError == nil {
				t.Errorf("expected '%s' not to error; got '%v'", test.command, err)
			}

			if test.expectedError != nil && err == nil {
				t.Errorf("expected error '%s'; got '%v'", test.expectedError.Error(), err)
			}

			if test.expectedError != nil && err != nil && test.expectedError.Error() != err.Error() {
				t.Errorf("expected error '%s'; got '%v'", test.expectedError.Error(), err.Error())
			}

			if string(output) != test.expectedOutput {
				t.Logf("expected output: \n%s", test.expectedOutput)
				t.Logf("got output: \n%s", output)
				t.Errorf("received unexpected output from '%s'", test.command)
			}
		})
	}
}

func expectedOutput(heading string) string {
	return fmt.Sprintf(`## %s

Terraform state outputs.

| Output | Value | Type
| --- | --- | --- |
| a_basic_map | map[foo:bar number:42] | map[string]interface {}
| a_list | [foo bar] | []interface {}
| a_nested_map | map[baz:map[bar:baz id:123] foo:bar number:42] | map[string]interface {}
| a_sensitive_value | sensitive; redacted | string
| a_string | foo | string

`, heading)
}

func expectedHTMLOutput(heading string) string {
	return fmt.Sprintf(`<h2>%s</h2>
<p>Terraform state outputs.</p>
<table>
  <tr>
    <th>Output</th>
    <th>Value</th>
    <th>Type</th>
  </tr>

  <tr>
    <td>a_basic_map</td>
    <td><pre>{
  "foo": "bar",
  "number": 42
}</pre></td>
    <td>map[string]interface {}</td>
  </tr>

  <tr>
    <td>a_list</td>
    <td><pre>[
  "foo",
  "bar"
]</pre></td>
    <td>[]interface {}</td>
  </tr>

  <tr>
    <td>a_nested_map</td>
    <td><pre>{
  "baz": {
    "bar": "baz",
    "id": "123"
  },
  "foo": "bar",
  "number": 42
}</pre></td>
    <td>map[string]interface {}</td>
  </tr>

  <tr>
    <td>a_sensitive_value</td>
    <td><pre>sensitive; redacted</pre></td>
    <td>string</td>
  </tr>

  <tr>
    <td>a_string</td>
    <td><pre>"foo"</pre></td>
    <td>string</td>
  </tr>

</table>
`, heading)
}
