package templateManager

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"
)

type testPerson struct { Name string; Age int; Joined time.Time; Nested *testPerson }
func (p testPerson) Initial() string { return p.Name[:1] }

// Runs the same expressions with both template engines
func testExpressions(tester *testing.T, params Params, tests map[string]string) {
	tester.Helper()
	for input, expected := range tests {
		for _, engine := range []string{"text", "html"} {
			tm, _ := testManager(tester, testFiles{ "a.html": input })
			testRender(tester, tm.TemplateEngine(engine), "a.html", params, expected)
		}
	}
}

func TestListFunctions(tester *testing.T) {
	people := []testPerson{{Name: "bob", Age: 30, Joined: time.Unix(200, 0)}, {Name: "Al", Age: 4, Joined: time.Unix(300, 0)}, {Name: "cy", Age: 30, Joined: time.Unix(100, 0)}}
	params := Params{
		"Numbers":	[]int{3, 10, 2, 3},
		"Array":	[3]int{3, 1, 2},
		"Words":	[]string{"pear", "Apple", "fig", "apple"},
		"Mixed":	[]any{"b", nil, 2.5, 1, true, "a"},
		"Map":		map[string]int{"z": 1, "a": 3, "m": 2},
		"People":	people,
		"Pointers":	[]*testPerson{&people[0], nil, &people[1]},
		"Maps":		[]map[string]any{{"n": 2}, {}, {"n": 1}},
		"Empty":	[]string{},
		"Big":		[]int64{math.MaxInt64, math.MaxInt64 - 1},
	}

	testExpressions(tester, params, map[string]string{
		`{{ sort .Numbers }}{{ .Numbers }}`:	`[2 3 3 10][3 10 2 3]`,
		`{{ .Numbers | sort | reverse }}`:		`[10 3 3 2]`,
		`{{ sort .Array }}`:					`[1 2 3]`,
		`{{ sort .Words }}`:					`[Apple apple fig pear]`,
		`{{ range sort .Mixed }}{{ . }},{{ end }}`:	`true,1,2.5,a,b,,`,
		`{{ sort .Map }}`:						`[1 2 3]`,
		`{{ sort .Empty }}`:					`[]`,
		`{{ sort .Big | first }}`:				`9223372036854775806`,
		`{{ range sort (list 3 "a" 1) }}{{ . }}{{ end }}`:					`13a`,
		`{{ range sort "Name" .People }}{{ .Name }} {{ end }}`:				`Al bob cy `,
		`{{ range .People | sort "Age" }}{{ .Name }} {{ end }}`:				`Al bob cy `,
		`{{ range sort "Joined" .People }}{{ .Name }} {{ end }}`:			`cy bob Al `,
		`{{ range sort "Initial" .People }}{{ .Name }} {{ end }}`:			`Al bob cy `,
		`{{ range sort "Name" .Pointers }}{{ if . }}{{ .Name }}{{ else }}-{{ end }}{{ end }}`:	`Albob-`,
		`{{ range sort "n" .Maps }}{{ .n }},{{ end }}`:						`1,2,,`,
		`{{ reverse "héllo" }}{{ reverse .Array }}`:		`olléh[2 1 3]`,
		`{{ unique .Numbers }}{{ unique .Words }}`:		`[3 10 2][pear Apple fig apple]`,
		`{{ unique .Maps | len }}`:						`3`,
		`{{ chunk 2 .Array }}{{ chunk 5 .Array }}{{ chunk 2 .Empty }}`:	`[[3 1] [2]][[3 1 2]][]`,
		`{{ range chunk 2 .People }}<p>{{ range . }}{{ .Name }}{{ end }}</p>{{ end }}`:	`<p>bobAl</p><p>cy</p>`,
		`{{ min 3 1.5 2 }} {{ max 3 1.5 2 }}`:				`1.5 3`,
		`{{ min .Numbers }} {{ max .Numbers .Array 11 }} {{ max .Map }}`:	`2 11 3`,
		`{{ 5 | min 3 }} {{ max .Missing 2 }} {{ max .Empty 2 }}`:			`3 2 2`,
		`{{ min .Words }}`:									`Apple`,
	})

	for input, expected := range map[string]string{
		`{{ sort 5 }}`:						"can't handle items of type int",
		`{{ sort .Missing }}`:				"untyped nil",
		`{{ sort "Nope" .People }}`:		"do not have a value named: Nope",
		`{{ chunk 0 .Numbers }}`:			"greater than zero",
		`{{ min .Empty }}`:					"requires at least one value",
	} {
		tm, _ := testManager(tester, testFiles{ "a.html": input })
		tm.AddParams("a.html", params)
		testRenderError(tester, tm, "a.html", expected)
	}
}

func TestShuffle(tester *testing.T) {
	original := []int{}
	for i := range 100 {
		original = append(original, i)
	}

	result, _ := shuffle(reflect.ValueOf(original))
	shuffled := result.Interface().([]int)
	if slices.Equal(shuffled, original) || !slices.IsSorted(original) {
		tester.Errorf("shuffle() should change the order of a copy")
	}
	slices.Sort(shuffled)
	if !slices.Equal(shuffled, original) {
		tester.Errorf("shuffle() should keep every item")
	}
}

func TestTextFunctions(tester *testing.T) {
	testExpressions(tester, Params{
		"Sizes":	[]int{1, 2048},
		"Prices":	map[string]any{"a": 1234.5, "b": "1000"},
		"Titles":	[]string{"A b", "C"},
		"Small":	float32(3.14),
	}, map[string]string{
		`{{ numberformat 1234567 }} {{ numberformat 999 }} {{ numberformat -1234 }} {{ numberformat -123 }}`:	`1,234,567 999 -1,234 -123`,
		`{{ numberformat 1234.56 }} {{ numberformat .Small }} {{ numberformat "1234.5" }}`:		`1,234.56 3.14 1,234.5`,
		`{{ numberformat 2 1234 }} {{ 1234.005 | numberformat 1 }} {{ numberformat 0 2.5 }}`:	`1,234.00 1,234.0 3`,
		`{{ numberformat 2 "," 1234.5 }} {{ numberformat 2 "," "." 1234567.5 }}`:				`1,234,50 1.234.567,50`,
		`{{ numberformat 0 -0.4 }} {{ numberformat 9223372036854775807 }}`:						`0 9,223,372,036,854,775,807`,
		`{{ range $k, $v := numberformat 2 .Prices }}{{ $k }}{{ $v }} {{ end }}`:				`a1,234.50 b1,000.00 `,
		`{{ filesize 0 }}, {{ filesize 1 }}, {{ filesize 1023 }}, {{ filesize 1024 }}`:			`0 bytes, 1 byte, 1023 bytes, 1 KB`,
		`{{ filesize 2516582 }}, {{ filesize 1048575 }}, {{ filesize 2 1300000 }}, {{ filesize 0 1600 }}`:	`2.4 MB, 1 MB, 1.24 MB, 2 KB`,
		`{{ filesize -2048 }}, {{ filesize "5368709120" }}, {{ filesize 10737418240 }}`:			`-2 KB, 5 GB, 10 GB`,
		`{{ range filesize .Sizes }}{{ . }},{{ end }}`:			`1 byte,2 KB,`,
		`{{ slugify "  Crème Brûlée & Don't -- Stop! 2 " }}`:	`creme-brulee-dont-stop-2`,
		`{{ slugify "Straße ÆØÅ" }} {{ slugify "世界 Hello" }} {{ slugify "e\u0301a" }} {{ slugify 12 }}`:	`strasse-aeoa 世界-hello ea 12`,
		`{{ range slugify .Titles }}{{ . }},{{ end }}`:			`a-b,c,`,
		`{{ repeat 3 "ab" }}{{ "x" | repeat 0 }}{{ repeat 2 .Titles }}`:	`ababab[A bA b CC]`,
		`{{ capsentence "hello there. how are you?  fine! 3 dogs. v1.2 ok" }}`:	`Hello there. How are you?  Fine! 3 dogs. V1.2 ok`,
		`{{ capsentence .Titles }}{{ capsentence "éa" }}`:		`[A b C]Éa`,
	})
}

func TestTitleApostrophes(tester *testing.T) {
	for input, expected := range map[string]string{
		"don't I'll we've":			"Don't I'll We've",
		"O'NEIL'S":					"O'Neil's",
		"jean-luc d’arcy":			"Jean-Luc D’Arcy",
		"'quoted' words":			"'Quoted' Words",
		"grade d's 1st":			"Grade D's 1st",
	} {
		if result := titleHelper(input); result != expected {
			tester.Errorf("title(%s)\n\tProduced: %s\n\tExpected: %s", input, result, expected)
		}
	}

	if result, _ := capsentence(reflect.ValueOf("<p class=\"a\">one. <b>two</b> < three</p>")); result.String() != "<p class=\"a\">One. <b>Two</b> < three</p>" {
		tester.Errorf("capsentence() should ignore HTML tags: %s", result)
	}
}

func TestNaturaltime(tester *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 400, time.UTC)
	day := 24 * time.Hour
	for ago, expected := range map[time.Duration]string{
		0:								"just now",
		59 * time.Second:				"just now",
		-30 * time.Second:				"just now",
		time.Minute:					"1 minute ago",
		119 * time.Minute:				"1 hour ago",
		3 * time.Hour:					"3 hours ago",
		-3 * time.Hour + 400:			"in 3 hours",
		day:							"1 day ago",
		-2 * day:						"in 2 days",
		8 * day:						"1 week ago",
		30 * day:						"4 weeks ago",
		31 * day:						"1 month ago",
		364 * day:						"11 months ago",
		800 * day:						"2 years ago",
	} {
		if result := naturaltimeHelper(now.Add(-ago), now); result != expected {
			tester.Errorf("naturaltime(%s)\n\tProduced: %s\n\tExpected: %s", ago, result, expected)
		}
	}

	past := time.Now().Add(-5 * time.Hour)
	testExpressions(tester, Params{"Time": past, "Pointer": &past, "Unix": past.Unix(), "String": past.Format(time.RFC3339)}, map[string]string{
		`{{ naturaltime .Time }}|{{ .Pointer | naturaltime }}|{{ naturaltime .Unix }}|{{ naturaltime .String }}`: `5 hours ago|5 hours ago|5 hours ago|5 hours ago`,
	})
}

type testPointerStringer struct { value string }
func (s *testPointerStringer) String() string { return "string:" + s.value }

func TestMissingValues(tester *testing.T) {
	params := Params{"Nil": nil, "Zero": 0, "Map": map[string]any{}, "Item": &struct{ Value testPointerStringer }{ testPointerStringer{"a"} }, "List": []any{nil, 1}}
	testExpressions(tester, params, map[string]string{
		`[{{ .Missing }}{{ .Nil }}{{ .Map.Missing }}]`:			`[]`,
		`[{{ .Zero }}{{ len .Map }}]`:							`[00]`,
		`[{{ if true }}{{ .Missing }}{{ else }}{{ end }}{{ with .Map }}{{ else }}{{ .Missing }}{{ end }}{{ range .List }}{{ . }}{{ end }}]`:	`[1]`,
		`[{{ $x := .Missing }}{{ $x }}{{ firstof "" 0 }}]`:		`[]`,
		`{{ define "a" }}[{{ .Missing }}]{{ end }}{{ template "a" . }}{{ block "b" . }}[{{ .Missing }}]{{ end }}`:	`[][]`,
	})

	// Values that can only be displayed via a pointer must still work
	tm, _ := testManager(tester, testFiles{ "a.html": `{{ .Item.Value }}` })
	testRender(tester, tm, "a.html", params, "string:a")

	tm, _ = testManager(tester, testFiles{ "a.html": `{{ .Missing }}` })
	testRender(tester, tm.MissingKey("default"), "a.html", params, "<no value>")

	tm, _ = testManager(tester, testFiles{ "a.html": `{{ .Missing }}` })
	testRenderError(tester, tm.MissingKey("error"), "a.html", "map has no entry")
}
