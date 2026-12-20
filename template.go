package templateManager

import (
	"fmt"
	"io"
	TT "text/template"
	HT "html/template"
	"reflect"
	"text/template/parse"
)

func NewTemplate(typ string, name string) *Template {
	if typ == "html" {
		return NewHtmlTemplate(name)
	}
	return NewTextTemplate(name)
}
func NewTextTemplate(name string) *Template {
	template := &Template{ nil, nil }
	template.InitText(name)
	return template
}
func NewHtmlTemplate(name string) *Template {
	template := &Template{ nil, nil }
	template.InitHtml(name)
	return template
}

/*
Allows the use of either HTML or Text template packages
*/
type Template struct {
	html *HT.Template
	text *TT.Template
}
func (t *Template) InitText(name string) *TT.Template {
	t.text = TT.New(name)
	t.html = nil
	return t.text
}
func (t *Template) InitHtml(name string) *HT.Template {
	t.html = HT.New(name)
	t.text = nil
	return t.html
}
func (t *Template) Delims(left string, right string) *Template {
	if t.Type() == "text" {
		t.text.Delims(left, right)
	} else if t.Type() == "html" {
		t.html.Delims(left, right)
	}
	return t
}
func (t *Template) Execute(wr io.Writer, data any) error {
	if t.Type() == "text" {
		return t.text.Execute(wr, data)
	} else if t.Type() == "html" {
		return t.html.Execute(wr, data)
	}
	return fmt.Errorf("templateManager Template not loaded correctly")
}
func (t *Template) ExecuteTemplate(wr io.Writer, name string, data any) error {
	if t.Type() == "text" {
		return t.text.ExecuteTemplate(wr, name, data)
	} else if t.Type() == "html" {
		return t.html.ExecuteTemplate(wr, name, data)
	}
	return fmt.Errorf("templateManager Template not loaded correctly")
}
func (t *Template) Funcs(funcs map[string]any) *Template {
	if t.Type() == "text" {
		t.text.Funcs(funcs)
	} else if t.Type() == "html" {
		t.html.Funcs(funcs)
	}
	return t
}
func (t *Template) Lookup(name string) *Template {
	if t.Type() == "text" {
		template := t.text.Lookup(name)
		if template == nil {
			return nil
		}
		return &Template{ nil, template }
	} else if t.Type() == "html" {
		template := t.html.Lookup(name)
		if template == nil {
			return nil
		}
		return &Template{ template, nil }
	}
	return nil
}
func (t *Template) NewSubTemplate(name string) *Template {
	if t.Type() == "text" {
		template := t.text.New(name)
		return &Template{ nil, template }
	} else if t.Type() == "html" {
		template := t.html.New(name)
		return &Template{ template, nil }
	}
	return t
}
func (t *Template) Option(opt ...string) *Template {
	if t.Type() == "text" {
		t.text.Option(opt...)
	} else if t.Type() == "html" {
		t.html.Option(opt...)
	}
	return t
}
func (t *Template) Parse(text string) (*Template, error) {
	var err error
	if t.Type() == "text" {
		_, err = t.text.Parse(text)
	} else if t.Type() == "html" {
		_, err = t.html.Parse(text)
	} else {
		err = fmt.Errorf("templateManager Template not loaded correctly")
	}
	return t, err
}
func (t *Template) Type() string {
	if t.text == nil && t.html == nil {
		return "invalid"
	} else if t.text == nil {
		return "html"
	}
	return "text"
}

// The name of the function that is added to the end of every action that outputs a value
const blankFunction = "blank_if_missing"

/*
Ensures that missing values output nothing. The `text/template` package always outputs "<no value>" for these if the template's 
data is a `map[string]any`, regardless of the `missingkey` option. This is the same method that `html/template` uses to escape values.
*/
func (t *Template) HideMissingValues() *Template {
	if t.Type() == "text" {
		for _, template := range t.text.Templates() {
			if template.Tree != nil && template.Tree.Root != nil {
				hideMissingValues(template.Tree.Root)
			}
		}
	}
	return t
}

// Adds the `blankFunction` to all actions within `node`
func hideMissingValues(node parse.Node) {
	switch typed := node.(type) {
		case *parse.ListNode:
			if typed != nil {
				for _, child := range typed.Nodes {
					hideMissingValues(child)
				}
			}
		case *parse.IfNode:
			hideMissingValues(typed.List)
			hideMissingValues(typed.ElseList)
		case *parse.RangeNode:
			hideMissingValues(typed.List)
			hideMissingValues(typed.ElseList)
		case *parse.WithNode:
			hideMissingValues(typed.List)
			hideMissingValues(typed.ElseList)
		case *parse.ActionNode:
			commands := typed.Pipe.Cmds
			if len(typed.Pipe.Decl) > 0 || len(commands) == 0 {
				return
			}
			// Templates may be visited more than once
			if last, ok := commands[len(commands) - 1].Args[0].(*parse.IdentifierNode); ok && last.Ident == blankFunction {
				return
			}
			typed.Pipe.Cmds = append(commands, &parse.CommandNode{
				NodeType:	parse.NodeCommand,
				Pos:		typed.Pos,
				Args:		[]parse.Node{ parse.NewIdentifier(blankFunction).SetPos(typed.Pos) },
			})
	}
}

// Replaces missing values with an empty string and leaves everything else as it is
func blankIfMissing(value reflect.Value) reflect.Value {
	if !reflectHelperUnpackInterface(value).IsValid() {
		return reflect.ValueOf("")
	}
	return value
}
