package templateManager

import (
	"bytes"
	"embed"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

//go:embed testdata/templates
var embeddedTemplates embed.FS

type testFiles map[string]string

// Restores the global error settings (other tests alter them) and silences the console
func testErrorSettings(tester *testing.T, halt bool) {
	tester.Helper()
	previousErrors, previousWarnings, previousHalt := consoleErrors, consoleWarnings, haltOnErrors
	consoleErrors, consoleWarnings, haltOnErrors = false, false, halt
	tester.Cleanup(func() {
		consoleErrors, consoleWarnings, haltOnErrors = previousErrors, previousWarnings, previousHalt
	})
}

func testWriteFile(tester *testing.T, directory string, name string, content string) {
	tester.Helper()
	path := filepath.Join(directory, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		tester.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		tester.Fatal(err)
	}
}

// Creates a `TemplateManager` that uses temporary template files
func testManager(tester *testing.T, files testFiles) (*TemplateManager, string) {
	tester.Helper()
	testErrorSettings(tester, true)
	directory := tester.TempDir()
	for name, content := range files {
		testWriteFile(tester, directory, name, content)
	}

	return Init(directory, ".html"), directory
}

func testRender(tester *testing.T, tm *TemplateManager, name string, params Params, expected string) {
	tester.Helper()
	buffer := &bytes.Buffer{}
	if err := tm.Render(name, params, buffer); err != nil {
		tester.Fatalf("Render(%s) failed: %s", name, err)
	}
	if buffer.String() != expected {
		tester.Errorf("Render(%s)\n\tProduced: %s\n\tExpected: %s", name, buffer.String(), expected)
	}
}

func testRenderError(tester *testing.T, tm *TemplateManager, name string, expected string) {
	tester.Helper()
	buffer := &bytes.Buffer{}
	err := tm.Render(name, Params{}, buffer)
	if err == nil || !strings.Contains(err.Error(), expected) {
		tester.Errorf("Render(%s) should fail with: %s, not: %v", name, expected, err)
	}
	if buffer.Len() > 0 {
		tester.Errorf("Render(%s) should not write anything when it fails", name)
	}
}

func TestRenderLayouts(tester *testing.T) {
	tm, _ := testManager(tester, testFiles{
		"layouts/base.html":	`{{ var "Depth" }} base {{ end }}{{ var "Base" }} yes {{ end }}[{{ block "content" . }}default{{ end }}|{{ template "partials/footer.html" . }}]`,
		"layouts/main.html":	`{{ extends "layouts/base.html" }}{{ var "Depth" }} main {{ end }}`,
		"partials/footer.html":	`{{ var "Depth" }} footer {{ end }}{{ .Depth }}/{{ .Base }}`,
		"home.html":			`{{ extends "layouts/main.html" }}{{ define "content" }}{{ .Title }}{{ end }}`,
		"pages/about.html":		`{{ extends "layouts/main.html" }}{{ var "Depth" }} about {{ end }}`,
	})

	testRender(tester, tm, "home.html", Params{"Title": "Home"}, "[Home|main/yes]")
	testRender(tester, tm, "pages/about.html", nil, "[default|about/yes]")
	testRender(tester, tm, "pages/about.html", Params{"Depth": "render"}, "[default|render/yes]")
	testRenderError(tester, tm, "layouts/main.html", "not found")
}

func TestRenderEmbedded(tester *testing.T) {
	testErrorSettings(tester, true)
	for _, engine := range []string{"text", "html"} {
		tm := InitEmbed(embeddedTemplates, "testdata/templates", ".html").TemplateEngine(engine)
		testRender(tester, tm, "home.html", Params{"Title": "Home"}, `<html lang="en">Home: <b>hello</b></html>`)
	}
}

func TestRenderDoesNotAlterParams(tester *testing.T) {
	tm, _ := testManager(tester, testFiles{ "a.html": `{{ var "X" }} 1 {{ end }}{{ .X }}` })

	params := Params{"Y": 2}
	testRender(tester, tm, "a.html", params, "1")
	if !reflect.DeepEqual(params, Params{"Y": 2}) {
		tester.Errorf("Params were altered: %v", params)
	}
}

func TestTemplateVariables(tester *testing.T) {
	tests := map[string]any{
		`[]`:							[]string{},
		`[ ]`:							[]string{},
		`{}`:							map[string]string{},
		`[1, 2]`:						[]int{1, 2},
		`[1, 2.5]`:						[]float64{1, 2.5},
		`[true, False]`:				[]bool{true, false},
		`["1", "2"]`:					[]string{"1", "2"},
		`["1", "a"]`:					[]string{"1", "a"},
		`[[1, 2], [3.5]]`:				[][]float64{{1, 2}, {3.5}},
		`[[1, 2], []]`:					[][]int{{1, 2}, {}},
		`[[]]`:							[][]string{{}},
		`[["a"], ["1"]]`:				[][]string{{"a"}, {"1"}},
		`{"a": 1, "b": 2.5}`:			map[string]float64{"a": 1, "b": 2.5},
		`{"a": "1", "b": "x"}`:			map[string]string{"a": "1", "b": "x"},
		`{"a": "1", "b": "2"}`:			map[string]string{"a": "1", "b": "2"},
		`{1: "a", 2: "b"}`:				map[int]string{1: "a", 2: "b"},
		`{true: 1, false: 0}`:			map[bool]int{true: 1, false: 0},
		`T`:							"T",
		`Infinity`:						"Infinity",
	}

	for input, expected := range tests {
		tm, _ := testManager(tester, testFiles{ "a.html": `{{ var "X" }} ` + input + ` {{ end }}` })
		if err := tm.Parse(); err != nil {
			tester.Errorf("%s: %s", input, err)
		} else if value := tm.buildParams("a.html", nil)["X"]; !reflect.DeepEqual(value, expected) {
			tester.Errorf("%s\n\tProduced: %#v\n\tExpected: %#v", input, value, expected)
		}
	}
}

func TestLocalAndRecursiveTemplates(tester *testing.T) {
	tm, _ := testManager(tester, testFiles{
		"local.html":	`{{ define "x" }}hi{{ end }}{{ template "x" . }}`,
		"tree.html":	`({{ .Name }}{{ range .Children }}{{ template "tree.html" . }}{{ end }})`,
	})

	testRender(tester, tm, "local.html", nil, "hi")

	type node struct { Name string; Children []node }
	testRender(tester, tm, "tree.html", Params{"Name": "a", "Children": []node{{"b", []node{{"c", nil}}}, {"d", nil}}}, "(a(b(c))(d))")

	tm, _ = testManager(tester, testFiles{ "a.html": `{{ template "missing.html" . }}` })
	testRenderError(tester, tm, "a.html", "missing.html")

	tm, _ = testManager(tester, testFiles{ "a.html": `{{ extends "b.html" }}`, "b.html": `{{ extends "a.html" }}` })
	testRenderError(tester, tm, "a.html", "cannot extend itself")
}

func TestCustomDelimiters(tester *testing.T) {
	for _, delimiters := range [][2]string{{"{%", "%}"}, {"[[", "]]"}, {"<<", ">>"}, {"((", "))"}} {
		files := testFiles{
			"layouts/main.html":	`{{ var "X" }} x {{ end }}|{{ block "content" . }}{{ end }}|`,
			"components/Bold.html":	`<b>{{ .Id }}{{ render .ComponentContent . }}</b>`,
			"a.html":				`{{ extends "layouts/main.html" }}{{ define "content" }}<Bold Id="{{ .X }}">1</Bold>{{ end }}`,
		}
		for name, content := range files {
			files[name] = strings.NewReplacer("{{", delimiters[0], "}}", delimiters[1]).Replace(content)
		}

		tm, _ := testManager(tester, files)
		tm.Delimiters(delimiters[0], delimiters[1])
		testRender(tester, tm, "a.html", nil, "|<b>x1</b>|")
	}
}

func TestMultipleManagers(tester *testing.T) {
	files := testFiles{ "components/Foo.html": "F", "a.html": "<Foo>" }
	first, _ := testManager(tester, files)
	first.Reload(true)
	testRender(tester, first, "a.html", nil, "F")

	second, _ := testManager(tester, testFiles{ "a.html": `{% .X %}` })
	second.Delimiters("{%", "%}")
	testRender(tester, second, "a.html", Params{"X": 1}, "1")
	testRender(tester, first, "a.html", nil, "F")
}

func TestVariablePrecedence(tester *testing.T) {
	tm, _ := testManager(tester, testFiles{
		"layouts/main.html":	`{{ var "A" }} layout {{ end }}{{ var "B" }} layout {{ end }}{{ .A }}/{{ .B }}/{{ .C }}`,
		"a.html":				`{{ extends "layouts/main.html" }}{{ var "A" }} file {{ end }}`,
	})
	tm.AddParams("a.html", Params{"A": "go", "B": "go"}).AddParams("layouts/main.html", Params{"B": "go-layout", "C": "go-layout"})

	testRender(tester, tm, "a.html", nil, "file/go/go-layout")
	testRender(tester, tm, "a.html", Params{"A": "render"}, "render/go/go-layout")
}

func TestReload(tester *testing.T) {
	tm, directory := testManager(tester, testFiles{
		"layouts/main.html":	`{{ var "X" }} old {{ end }}{{ .X }}/{{ .P }}`,
		"a.html":				`{{ extends "layouts/main.html" }}`,
	})
	tm.Reload(true).AddParam("a.html", "P", "param")
	testRender(tester, tm, "a.html", nil, "old/param")

	testWriteFile(tester, directory, "layouts/main.html", `{{ var "X" }} new {{ end }}{{ .X }}/{{ .P }}!`)
	testRender(tester, tm, "a.html", nil, "new/param!")
}

func TestFailedParse(tester *testing.T) {
	tm, directory := testManager(tester, testFiles{
		"components/Foo.html":	"F",
		"a.html":				"a",
		"b.html":				"{{ broken",
		"c.html":				"c",
	})

	for i := 0; i < 2; i++ {
		if tm.Parse() == nil {
			tester.Errorf("Parse() attempt %d should have failed", i + 1)
		}
	}

	testWriteFile(tester, directory, "b.html", "b")
	testRender(tester, tm, "c.html", nil, "c")
}

func TestFatalErrorsAreAlwaysReturned(tester *testing.T) {
	tm, _ := testManager(tester, testFiles{ "a.html": `{{ template "x" }}{{ define "x" }}{{ index .Y 100 }}{{ end }}`, "b.html": `{{ divide 0 1 }}` })
	haltOnErrors = false

	testRenderError(tester, tm, "100%.html", "template 100%.html not found")
	testRenderError(tester, tm, "a.html", "FATAL")
	testRender(tester, tm, "b.html", nil, "1")
}

func TestConcurrentRender(tester *testing.T) {
	for _, reload := range []bool{false, true} {
		tm, _ := testManager(tester, testFiles{
			"components/Foo.html":	"F{{ .Id }}",
			"a.html":				`{{ var "X" }} 1 {{ end }}{{ .X }}<Foo Id=2>`,
		})
		tm.Reload(reload)

		shared := Params{}
		wait := sync.WaitGroup{}
		for i := 0; i < 20; i++ {
			wait.Add(1)
			go func() {
				defer wait.Done()
				if err := tm.Render("a.html", shared, io.Discard); err != nil {
					tester.Error(err)
				}
			}()
		}
		wait.Wait()
	}
}

func TestComponents(tester *testing.T) {
	components := testFiles{
		"components/Bold.html":			`<b>{{ render .ComponentContent . }}</b>`,
		"components/Text.html":			`[{{ .T }}]`,
		"components/Type.html":			`{{ printf "%T" .T }}`,
		"components/Wrapper.html":		`({{ .T }}<Bold>inner</Bold>)`,
		"components/Tabset.html":		`{{ range .Tab }}({{ . }}){{ end }}{{ range .TabContent }}<{{ . }}>{{ end }}`,
		"components/Tab.html":			`{{ .ParentPosition }}{{ render .ComponentContent . }}`,
		"components/TabContent.html":	`{{ with .Active }}*{{ end }}{{ render .ComponentContent . }}`,
	}

	tests := map[string]string{
		`<Bold>1</Bold>`:								`<b>1</b>`,
		`<Bold>1<Bold>2</Bold>3</Bold>`:				`<b>1<b>2</b>3</b>`,
		`<Bold>1</Bold>-<Bold>2</Bold>`:				`<b>1</b>-<b>2</b>`,
		`<Bold>{{ if true }}y{{- end -}}</Bold>`:		`<b>y</b>`,
		`<Text T="a"><Text T="b">`:						`[a][b]`,
		`<Text T="a"/>c</Text>`:						`[a]c</Text>`,
		`<Bold><Text T="a"></Bold>`:					`<b>[a]</b>`,
		`<Text T="a > b">`:								`[a > b]`,
		`<Text T='single "quoted"'>`:					`[single "quoted"]`,
		`<Text T="{{ .Name }}">`:						`[bob]`,
		`<Text T="{{- .Name -}}">`:						`[bob]`,
		`<Text T="hi {{ .Name }}!">`:					`[hi bob!]`,
		`<Text T="{{ .N }}{{ .N }}">`:					`[55]`,
		`<Text T="hi {{ .Missing }}">`:					`[hi ]`,
		`<Text T="{{ upper "a>b" }}">`:					`[A>B]`,
		`{{ $x := 3 }}<Text T="{{ $x }}-{{ $x }}">`:	`[3-3]`,
		`<Text T="C:\new">`:							`[C:\new]`,
		`<Text T="">`:									`[]`,
		"<Text\n\tT = \"a\"\n>":						`[a]`,
		`<Type T=1><Type T=-1.5><Type T="1"><Type T=2/>`:	`intfloat64stringint`,
		`<Wrapper T="x">`:								`(x<b>inner</b>)`,
		`{{ "<Text>" }}<Textual>`:						`<Text><Textual>`,
		`<Tabset><x-Tab>A</x-Tab> <x-TabContent>a</x-TabContent><x-Tab>B</x-Tab><x-TabContent Active=1><Bold>b</Bold></x-TabContent></Tabset>`:	`(0A)(1B)<a><*<b>b</b>>`,
		`<Tabset><x-Tab><Tabset><x-Tab>A</x-Tab></Tabset></x-Tab></Tabset>`:	`(0(0A))`,
	}

	for input, expected := range tests {
		files := testFiles{ "a.html": input }
		for name, content := range components {
			files[name] = content
		}
		tm, _ := testManager(tester, files)
		testRender(tester, tm, "a.html", Params{"Name": "bob", "N": 5}, expected)

		// Components must not depend upon functions that can be renamed
		tm, _ = testManager(tester, files)
		tm.RenameFunctions(map[string]string{"collection": "bundle", "list": "items"})
		testRender(tester, tm, "a.html", Params{"Name": "bob", "N": 5}, expected)
	}
}

type testUser struct { First string; Last string }
func (u testUser) Name() string { return u.First + " " + u.Last }

func TestComponentContentVariables(tester *testing.T) {
	params := Params{
		"Title":	"Home",
		"Nothing":	nil,
		"Tags":		[]string{"x", "", "z"},
		"Users":	[]testUser{{"A", "B"}, {"C", "D"}},
		"Maps":		[]map[string]string{{"Name": "m"}},
	}

	tests := map[string]string{
		`<Bold>{{ .Title }}</Bold>`:									`<b>Home</b>`,
		`<Bold><Bold>{{ .Title }}</Bold></Bold>`:						`<b><b>Home</b></b>`,
		`<Bold><Text T="{{ .Title }}"></Bold>`:							`<b>[Home]</b>`,
		`<Bold Title="attribute">{{ .Title }}</Bold>`:					`<b>attribute</b>`,
		`<Bold Id=1>{{ .Id }}{{ len .ComponentUuid }}</Bold>`:			`<b>136</b>`,
		`{{ range .Tags }}<Bold>{{ . }}</Bold>{{ end }}`:				`<b>x</b><b></b><b>z</b>`,
		`{{ range .Users }}<Bold>{{ .Name }}</Bold>{{ end }}`:			`<b>A B</b><b>C D</b>`,
		`{{ range .Maps }}<Bold Id=1>{{ .Name }}{{ .Id }}</Bold>{{ end }}`:	`<b>m1</b>`,
		`{{ range .Users }}<Bold>{{ $.Title }}</Bold>{{ end }}`:		`<b>Home</b><b>Home</b>`,
		`{{ range $i, $u := .Users }}<Bold>{{ $i }}{{ $u.First }}</Bold>{{ end }}`:				`<b>0A</b><b>1C</b>`,
		`{{ range $i, $u := .Users }}<Bold><Bold>{{ $i }}{{ $.Title }}</Bold></Bold>{{ end }}`:	`<b><b>0Home</b></b><b><b>1Home</b></b>`,
		`<Bold>{{ range $i, $t := .Tags }}{{ $i }}{{ $t }}{{ end }}{{ $x := "$y" }}{{ $x }}$z</Bold>`:	`<b>0x12z$y$z</b>`,
		`<Bold>{{/* it's $unused */}}{{ .Title }}</Bold>`:				`<b>Home</b>`,
		`{{ $n := .Nothing }}<Bold>{{ if $n }}a{{ else }}b{{ end }}</Bold>`:	`<b>b</b>`,
		`<Tabset>{{ .Ignored }}<x-Tab>{{ .Title }}{{ $.Title }}</x-Tab></Tabset>`:	`(HomeHome)`,
		`<Wrapper T="w">{{ .Title }}</Wrapper>`:						`<b>w|Home</b>`,
		`<Chosen T="c">{{ . }}{{ $.Title }}</Chosen>`:					`cHome`,
		`<Plain>{{ .Title }}</Plain><Plain>`:							`(Home)()`,
		`<Optional>a</Optional><Optional>`:								`yesno`,
	}

	for _, engine := range []string{"text", "html"} {
		for input, expected := range tests {
			tm, _ := testManager(tester, testFiles{
				"components/Bold.html":		`<b>{{ render .ComponentContent . }}</b>`,
				"components/Text.html":		`[{{ .T }}]`,
				"components/Tabset.html":	`{{ range .Tab }}({{ . }}){{ end }}`,
				"components/Tab.html":		`{{ render .ComponentContent . }}`,
				"components/Wrapper.html":	`<Bold>{{ .T }}|{{ render .ComponentContent . }}</Bold>`,
				"components/Chosen.html":	`{{ render .ComponentContent .T }}`,
				"components/Plain.html":	`({{ render .ComponentContent }})`,
				"components/Optional.html":	`{{ if .ComponentContent }}yes{{ else }}no{{ end }}`,
				"a.html":					input,
			})
			tm.TemplateEngine(engine)
			testRender(tester, tm, "a.html", params, expected)
		}
	}
}

func TestComponentEscaping(tester *testing.T) {
	expected := map[string]string{
		"text":	`<b title="<i>"><i></b>`,
		"html":	`<b title="&lt;i&gt;">&lt;i&gt;</b>`,
	}

	for engine, output := range expected {
		tm, _ := testManager(tester, testFiles{
			"components/Bold.html":	`<b title="{{ .T }}">{{ render .ComponentContent . }}</b>`,
			"a.html":				`<Bold T="{{ .X }}">{{ .X }}</Bold>`,
		})
		tm.TemplateEngine(engine)
		testRender(tester, tm, "a.html", Params{"X": "<i>"}, output)
	}
}

func TestHtmlFunctions(tester *testing.T) {
	params := Params{
		"List":		[]any{"<i>", 1, []string{"&"}},
		"Map":		map[string]string{"<k>": "<v>"},
		"Text":		"<i>\nb\n\nc",
		"Texts":	[]string{"<i>\nb"},
		"Named":	map[string]any{"a": "<i>\nb"},
		"Number":	5,
	}

	tests := []struct { input, text, html string } {
		{ `{{ ul .List }}`, `<ul><li><i></li><li>1</li><li><ul><li>&</li></ul></li></ul>`, `<ul><li>&lt;i&gt;</li><li>1</li><li><ul><li>&amp;</li></ul></li></ul>` },
		{ `{{ .List | ol }}`, `<ol><li><i></li><li>1</li><li><ol><li>&</li></ol></li></ol>`, `<ol><li>&lt;i&gt;</li><li>1</li><li><ol><li>&amp;</li></ol></li></ol>` },
		{ `{{ dl .Map }}`, `<dl><dt><k></dt><dd><v></dd></dl>`, `<dl><dt>&lt;k&gt;</dt><dd>&lt;v&gt;</dd></dl>` },
		{ `{{ ul "<i>" }}`, `<i>`, `&lt;i&gt;` },
		{ `{{ nl2br .Text }}`, `<i><br>b<br><br>c`, `&lt;i&gt;<br>b<br><br>c` },
		{ `{{ paragraph .Text }}`, `<p><i><br>b</p><p>c</p>`, `<p>&lt;i&gt;<br>b</p><p>c</p>` },
		{ `{{ range nl2br .Texts }}{{ . }}{{ end }}`, `<i><br>b`, `&lt;i&gt;<br>b` },
		{ `{{ key "a" (nl2br .Named) }}`, `<i><br>b`, `&lt;i&gt;<br>b` },
		{ `{{ nl2br .Number }}`, `5`, `5` },
		{ `{{ ul (nl2br .Texts) }}`, `<ul><li><i><br>b</li></ul>`, `<ul><li>&lt;i&gt;<br>b</li></ul>` },
		{ `{{ bullets .Texts }}{{ custom .Text }}`, "<ul><li><i>\nb</li></ul><u>", "<ul><li>&lt;i&gt;\nb</li></ul>&lt;u&gt;" },
	}

	for _, test := range tests {
		for engine, expected := range map[string]string{"text": test.text, "html": test.html} {
			tm, _ := testManager(tester, testFiles{ "a.html": test.input })
			tm.TemplateEngine(engine)
			if strings.Contains(test.input, "bullets") {
				tm.RenameFunction("ul", "bullets").AddFunction("custom", func(string) string { return "<u>" })
			}
			testRender(tester, tm, "a.html", params, expected)
		}
	}
}

func TestRenderFunctionErrors(tester *testing.T) {
	for _, input := range []string{`{{ render "missing.html" . }}`, `<Bold>{{ divide 0 1 }}</Bold>`} {
		tm, _ := testManager(tester, testFiles{ "components/Bold.html": `[{{ render .ComponentContent . }}]`, "a.html": input })
		testRenderError(tester, tm, "a.html", "render(")
	}
}

func TestComponentErrors(tester *testing.T) {
	tests := map[string]string{
		`<x-Text>`:									"must be placed directly within another component",
		`<Loop>`:									"cannot contain itself: Loop -> Other -> Loop",
		`<Extended>`:								"cannot use `extends`",
		`<Text T="{{ if .X }}a{{ end }}">`:			"assign the result to a variable first",
	}

	for input, expected := range tests {
		tm, _ := testManager(tester, testFiles{
			"components/Text.html":		`{{ .T }}`,
			"components/Loop.html":		`<Other>`,
			"components/Other.html":	`<Loop>`,
			"components/Extended.html":	`{{ extends "layouts/main.html" }}`,
			"layouts/main.html":		``,
			"a.html":					input,
		})
		testRenderError(tester, tm, "a.html", expected)
	}
}
