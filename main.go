package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

var (
	// Embed the entire templates directory in the compiled binary.
	//go:embed templates
	templates embed.FS

	// passed in at build time
	version string
)

const (
	stateDesc          string = "Optional; the state JSON output by 'terraform show -json'. Read from stdin if omitted"
	stateFileDesc      string = "Optional; the path to a local file containing 'terraform show -json' output"
	headingDesc        string = "Optional; the heading text for use in the printed output"
	outputDesc         string = "Optional; the output format. Supported values: md, html"
	templateFileDesc   string = "Optional; use a local Go template file instead of the built-in output format"
	descriptionDesc    string = "Optional; a contextual description preceding the outputs"
	defaultHeading     string = "Outputs"
	defaultDescription string = "Terraform state outputs."
	defaultOutput      string = "md"
	sensitive          string = "sensitive; redacted"
)

type data struct {
	Heading     string
	Description string
	Outputs     map[string]templateOutput
}

type templateOutput struct {
	Sensitive bool
	Value     any
	valueType string
}

func value(output templateOutput) string {
	return fmt.Sprintf("%v", output.Value)
}

func prettyPrintValue(output templateOutput) template.HTML {
	if output.Sensitive {
		return template.HTML(sensitive)
	}

	pretty, err := json.MarshalIndent(output.Value, "", "  ")
	if err != nil {
		exit(err)
	}

	return template.HTML(string(pretty))
}

func dataType(output templateOutput) string {
	return output.valueType
}

func loadTemplate(output, file string) (*template.Template, error) {
	funcs := template.FuncMap{
		"value":       value,
		"dataType":    dataType,
		"prettyPrint": prettyPrintValue,
	}
	if file != "" {
		return template.New(filepath.Base(file)).Funcs(funcs).ParseFiles(file)
	}

	path, err := getTemplatePath(output)
	if err != nil {
		return nil, err
	}
	return template.New(filepath.Base(path)).Funcs(funcs).ParseFS(templates, path)
}

func main() {
	stateJSON := flag.String("state", "", stateDesc)
	stateFile := flag.String("state-file", "", stateFileDesc)
	heading := flag.String("heading", defaultHeading, headingDesc)
	output := flag.String("output", defaultOutput, outputDesc)
	templateFile := flag.String("template-file", "", templateFileDesc)
	description := flag.String("description", defaultDescription, descriptionDesc)
	flag.Parse()

	args := flag.Args()
	if len(args) > 0 && strings.ToLower(strings.TrimSpace(args[0])) == "version" {
		fmt.Println(version)
		return
	}

	var stateReader io.Reader = bufio.NewReader(os.Stdin)
	if *stateJSON != "" {
		stateReader = strings.NewReader(*stateJSON)
	}

	if *stateJSON != "" && *stateFile != "" {
		exit(errors.New("'-state' and '-state-file' are mutually exclusive; specify just one"))
	}

	if *stateFile != "" {
		b, err := os.ReadFile(*stateFile)
		if err != nil {
			exit(err)
		}

		stateReader = strings.NewReader(string(b))
	}

	var state *tfjson.State
	if err := json.NewDecoder(stateReader).Decode(&state); err != nil {
		exit(err)
	}

	t, err := loadTemplate(*output, *templateFile)
	if err != nil {
		exit(err)
	}

	outputs := map[string]templateOutput{}
	if state.Values != nil {
		for name, output := range state.Values.Outputs {
			if output == nil {
				exit(fmt.Errorf("output %q is null", name))
			}
			// Redact before execution so even a direct .Value reference is safe.
			v := output.Value
			if output.Sensitive {
				v = sensitive
			}
			outputs[name] = templateOutput{
				Sensitive: output.Sensitive,
				Value:     v,
				valueType: fmt.Sprintf("%T", output.Value),
			}
		}
	}

	err = t.Execute(os.Stdout, data{
		Outputs:     outputs,
		Heading:     *heading,
		Description: *description,
	})
	if err != nil {
		exit(err)
	}
}

func getTemplatePath(output string) (string, error) {
	switch output {
	case "html":
		return "templates/html.tmpl", nil
	case "md":
		return "templates/markdown.tmpl", nil
	default:
		return "", fmt.Errorf("'%s' is not a supported output format. Supported formats: 'md' (default), 'html'", output)
	}
}

func exit(err error) {
	fmt.Fprintf(os.Stderr, "%s", err.Error())
	os.Exit(1)
}
