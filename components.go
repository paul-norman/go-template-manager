package templateManager

/*
Functions dedicated to finding HTML-style component tags in templates and converting them into standard template actions
*/

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/paul-norman/go-template-manager/fsWalk"
)

var (
	componentNumericAttribute	= regexp.MustCompile(`^-?(\d+\.?\d*|\.\d+)$`)
	componentDeclaration		= regexp.MustCompile(`\$(\w+)\s*(?:,\s*\$(\w+)\s*)?:=`)
	componentVariableName		= regexp.MustCompile(`^\w+`)
	componentControlAction		= regexp.MustCompile(`^(if|else|end|range|with|define|block|template|break|continue)\b`)
)

// A single opening or closing component tag, e.g. `<Youtube Id="1">`, `<x-Tab>` or `</Youtube>`
type componentTag struct {
	name		string
	attributes	string
	start		int
	end			int
	partner		int // Index of the matching closing tag (-1 if there isn't one)
	collected	bool // Uses the `x-` prefix
	closing		bool
	selfClosing	bool
}

// The `x-` prefixed components that were found directly within a parent component
type componentCollection struct {
	parentId	string
	names		[]string
	renders		map[string][]string
}

// The content wrapped by a component, along with everything that was available where the component was used.
// This allows the content to behave as though it had been written directly in the page.
type componentContent struct {
	name		string
	dot			any
	root		any
	variables	map[string]any
}

// Creates the `.ComponentContent` variable. `variables` are pairs of names and values.
func newComponentContent(name string, dot any, root any, variables ...any) *componentContent {
	content := &componentContent{ name: name, dot: dot, root: root, variables: make(map[string]any) }
	for i := 0; i + 1 < len(variables); i += 2 {
		content.variables[fmt.Sprint(variables[i])] = variables[i + 1]
	}

	return content
}

// Returns the name of the template that holds the content
func (c *componentContent) String() string {
	return c.name
}

// Prepares the data required by the content's template from the arguments that were passed to `render`
func (c *componentContent) getData(args ...any) map[string]any {
	dot := c.dot

	if len(args) > 0 {
		component, ok := args[0].(map[string]any)
		if ok && component["ComponentContent"] == any(c) {
			// The component shared all of its variables, so combine them with those of the page
			dot = c.mergeVariables(component)
		} else {
			// The component chose exactly what to share
			dot = args[0]
		}
	}

	// `Dot` is a slice because `range` is the only way to set `.` even if the value is empty
	return map[string]any{ "Dot": []any{dot}, "Root": c.root, "Variables": c.variables }
}

// Adds the variables of a component to those of the page (the component's take priority).
// If the component was used in a loop then `.` might be a single item that can't be added to, so it is left as it is.
func (c *componentContent) mergeVariables(component map[string]any) any {
	page := reflect.ValueOf(c.dot)
	if c.dot == nil || page.Kind() != reflect.Map || page.Type().Key().Kind() != reflect.String {
		return c.dot
	}

	merged := make(map[string]any, page.Len() + len(component))
	iter := page.MapRange()
	for iter.Next() {
		merged[iter.Key().String()] = iter.Value().Interface()
	}
	for key, value := range component {
		// Content can't render itself, so here `.ComponentContent` is always that of the component whose file this is in (if any)
		if key != "ComponentContent" {
			merged[key] = value
		}
	}

	return merged
}

// Replaces all component tags in `content` with template actions.
// Returns the new content and any template definitions that it needs (which must be placed at the top level of a file).
// `parents` holds the components currently being expanded, `collection` receives any `x-` prefixed components.
func (tm *TemplateManager) expandComponents(content string, directory string, parents []string, collection *componentCollection) (string, string, error) {
	if len(tm.components) == 0 {
		return content, "", nil
	}

	tags		:= tm.findComponentTags(content)
	body		:= strings.Builder{}
	defines		:= strings.Builder{}
	position	:= 0

	for i := 0; i < len(tags); i++ {
		tag := tags[i]
		if tag.closing {
			continue
		}

		end		:= tag.end
		inner	:= ""
		if tag.partner >= 0 {
			inner	= content[tag.end:tags[tag.partner].start]
			end		= tags[tag.partner].end
			i		= tag.partner
		}

		element, elementDefines, err := tm.expandComponent(tag, inner, directory, parents, collection)
		if err != nil {
			return "", "", err
		}

		body.WriteString(content[position:tag.start])
		body.WriteString(element)
		defines.WriteString(elementDefines)
		position = end
	}

	body.WriteString(content[position:])

	return body.String(), defines.String(), nil
}

// Converts one component (and everything that it wraps) into template actions
func (tm *TemplateManager) expandComponent(tag componentTag, inner string, directory string, parents []string, collection *componentCollection) (string, string, error) {
	if tag.collected && collection == nil {
		return "", "", fmt.Errorf("component <x-%s> must be placed directly within another component", tag.name)
	}

	id			:= uuid.NewString()
	name		:= strconv.Quote(tm.components[tag.name] + "-" + id)
	arguments	:= `"ComponentUuid" "` + id + `"`
	defines		:= ""

	attributes, err := tm.parseComponentAttributes(tag)
	if err != nil {
		return "", "", err
	}
	arguments += attributes

	if len(inner) > 0 {
		children := &componentCollection{ parentId: id, renders: make(map[string][]string) }

		innerBody, innerDefines, err := tm.expandComponents(inner, directory, parents, children)
		if err != nil {
			return "", "", err
		}

		content, contentDefine := tm.defineComponentContent("content-" + id, innerBody)
		arguments += ` "ComponentContent" ` + content
		defines += innerDefines + contentDefine

		for _, child := range children.names {
			arguments += ` "` + child + `" (component_list ` + strings.Join(children.renders[child], " ") + `)`
		}
	} else {
		arguments += ` "ComponentContent" nil`
	}

	componentBody, componentDefines, err := tm.getComponentContents(tag.name, directory, parents)
	if err != nil {
		return "", "", err
	}
	defines += componentDefines

	if !tag.collected {
		return tm.delimiterLeft + ` block ` + name + ` component_collection ` + arguments + ` -` + tm.delimiterRight + componentBody + tm.delimiterLeft + `- end ` + tm.delimiterRight, defines, nil
	}

	defines += tm.delimiterLeft + `- define ` + name + ` -` + tm.delimiterRight + componentBody + tm.delimiterLeft + `- end -` + tm.delimiterRight

	if _, ok := collection.renders[tag.name]; !ok {
		collection.names = append(collection.names, tag.name)
	}
	arguments = `"ParentUuid" "` + collection.parentId + `" "ParentPosition" ` + strconv.Itoa(len(collection.renders[tag.name])) + ` ` + arguments
	collection.renders[tag.name] = append(collection.renders[tag.name], `(render ` + name + ` (component_collection ` + arguments + `))`)

	return "", defines, nil
}

// Creates a template definition for wrapped content and the expression that passes it to a component.
// Templates can't normally use variables from elsewhere, so those that the content needs are passed in and declared again:
//  {{- define "content-RANDOM_ID" -}}
//  {{ $component_root := .Root -}} {{ $name := .Variables.name -}}
//  {{ range .Dot -}} wrapped content {{- end }}
//  {{- end -}}
func (tm *TemplateManager) defineComponentContent(name string, body string) (string, string) {
	left, right		:= tm.delimiterLeft, tm.delimiterRight
	body, variables	:= tm.findOuterVariables(body)

	content	:= `(component_content "` + name + `" . $`
	define	:= left + `- define "` + name + `" -` + right + left + ` $component_root := .Root -` + right

	for _, variable := range variables {
		content	+= ` "` + variable + `" $` + variable
		define	+= left + ` $` + variable + ` := .Variables.` + variable + ` -` + right
	}

	define += left + ` range .Dot -` + right + body + left + `- end ` + right + left + `- end -` + right

	return content + `)`, define
}

// Finds all variables (e.g. `$name`) that are used, but not declared, within `body`.
// The page's own `$` can't be declared again, so it is renamed to `$component_root`.
func (tm *TemplateManager) findOuterVariables(body string) (string, []string) {
	used		:= []string{}
	declared	:= []string{}
	output		:= strings.Builder{}

	for i := 0; i < len(body); {
		end := tm.findActionEnd(body, i)
		if end < 0 {
			output.WriteByte(body[i])
			i++
			continue
		}

		action := body[i:end]
		i = end

		if strings.HasPrefix(strings.TrimLeft(action[len(tm.delimiterLeft):], "- \t\r\n"), "/*") {
			output.WriteString(action)
			continue
		}

		for _, match := range componentDeclaration.FindAllStringSubmatch(action, -1) {
			declared = append(declared, match[1:]...)
		}

		var quote byte = 0
		for j := 0; j < len(action); j++ {
			output.WriteByte(action[j])

			if quote != 0 {
				if action[j] == '\\' && quote != '`' && j + 1 < len(action) {
					j++
					output.WriteByte(action[j])
				} else if action[j] == quote {
					quote = 0
				}
			} else if action[j] == '"' || action[j] == '\'' || action[j] == '`' {
				quote = action[j]
			} else if action[j] == '$' {
				variable := componentVariableName.FindString(action[j + 1:])
				if variable == "" {
					output.WriteString("component_root")
				} else if !slices.Contains(used, variable) {
					used = append(used, variable)
				}
			}
		}
	}

	outer := slices.DeleteFunc(used, func(variable string) bool { return slices.Contains(declared, variable) })

	return output.String(), outer
}

// Reads a component's file and expands any components that it uses itself
func (tm *TemplateManager) getComponentContents(name string, directory string, parents []string) (string, string, error) {
	for _, parent := range parents {
		if parent == name {
			return "", "", fmt.Errorf("component <%s> cannot contain itself: %s", name, strings.Join(append(parents, name), " -> "))
		}
	}

	buffer, err := fsWalk.ReadFile(directory + "/" + tm.components[name], tm.fileSystem)
	if err != nil {
		return "", "", err
	}

	content := tm.regexps["findVars"].ReplaceAllLiteralString(string(buffer), "")
	if tm.regexps["findExtends"].MatchString(content) {
		return "", "", fmt.Errorf("component <%s> cannot use `extends`", name)
	}

	parents = append(append([]string{}, parents...), name)

	return tm.expandComponents(content, directory, parents, nil)
}

// Finds all component tags in the order that they appear and pairs the opening tags with their closing tags
func (tm *TemplateManager) findComponentTags(content string) []componentTag {
	tags := []componentTag{}
	open := []int{}

	for i := 0; i < len(content); {
		if end := tm.findActionEnd(content, i); end > 0 {
			i = end
			continue
		}

		tag, ok := tm.readComponentTag(content, i)
		if !ok {
			i++
			continue
		}
		i = tag.end

		if tag.closing {
			// Any unclosed tags that were opened after the matching one are standalone, e.g. `<Youtube Id="1">`
			for j := len(open) - 1; j >= 0; j-- {
				opener := &tags[open[j]]
				if opener.name == tag.name && opener.collected == tag.collected {
					opener.partner	= len(tags)
					open			= open[:j]
					break
				}
			}
		} else if !tag.selfClosing {
			open = append(open, len(tags))
		}

		tags = append(tags, tag)
	}

	return tags
}

// Reads the component tag that begins at `start` (if there is one)
func (tm *TemplateManager) readComponentTag(content string, start int) (componentTag, bool) {
	tag := componentTag{ start: start, partner: -1 }

	if content[start] != '<' {
		return tag, false
	}

	i := start + 1
	if strings.HasPrefix(content[i:], "/") {
		tag.closing = true
		i++
	}
	if strings.HasPrefix(content[i:], "x-") {
		tag.collected = true
		i += 2
	}

	length := strings.IndexAny(content[i:], " \t\r\n/>")
	if length < 1 {
		return tag, false
	}

	tag.name = content[i:i + length]
	if _, ok := tm.components[tag.name]; !ok {
		return tag, false
	}

	i += length
	attributesStart := i
	for i < len(content) {
		if content[i] == '>' {
			tag.attributes	= content[attributesStart:i]
			tag.selfClosing	= strings.HasSuffix(tag.attributes, "/")
			tag.end			= i + 1
			return tag, true
		}

		if content[i] == '=' {
			i = tm.findAttributeEnd(content, skipWhitespace(content, i + 1))
		} else {
			i++
		}
	}

	return tag, false
}

// Finds the end of the attribute value that begins at `start`, ignoring anything inside quotes or template actions
func (tm *TemplateManager) findAttributeEnd(content string, start int) int {
	if start >= len(content) {
		return len(content)
	}

	quote := content[start]
	if quote != '"' && quote != '\'' {
		quote = 0
	} else {
		start++
	}

	for i := start; i < len(content); {
		if end := tm.findActionEnd(content, i); end > 0 {
			i = end
			continue
		}

		if quote == 0 && strings.IndexByte(" \t\r\n>", content[i]) >= 0 {
			return i
		} else if quote != 0 && content[i] == quote {
			return i + 1
		}
		i++
	}

	return len(content)
}

// Finds the end of the template action that begins at `start` (-1 if there isn't one)
func (tm *TemplateManager) findActionEnd(content string, start int) int {
	if !strings.HasPrefix(content[start:], tm.delimiterLeft) {
		return -1
	}

	i := start + len(tm.delimiterLeft)

	comment := strings.TrimLeft(strings.TrimPrefix(content[i:], "-"), " \t\r\n")
	if strings.HasPrefix(comment, "/*") {
		if end := strings.Index(content[i:], "*/"); end >= 0 {
			i += end + 2
		}
	}

	var quote byte = 0
	for ; i < len(content); i++ {
		if quote != 0 {
			if content[i] == '\\' && quote != '`' {
				i++
			} else if content[i] == quote {
				quote = 0
			}
		} else if strings.HasPrefix(content[i:], tm.delimiterRight) {
			return i + len(tm.delimiterRight)
		} else if content[i] == '"' || content[i] == '\'' || content[i] == '`' {
			quote = content[i]
		}
	}

	return -1
}

// Converts the attributes of a component tag into arguments for the `collection` function
func (tm *TemplateManager) parseComponentAttributes(tag componentTag) (string, error) {
	arguments	:= ""
	content		:= tag.attributes

	for i := skipWhitespace(content, 0); i < len(content); i = skipWhitespace(content, i) {
		start := i
		for i < len(content) && strings.IndexByte(" \t\r\n=", content[i]) < 0 {
			i++
		}
		name := content[start:i]

		i = skipWhitespace(content, i)
		if i >= len(content) || content[i] != '=' {
			continue
		}

		start	= skipWhitespace(content, i + 1)
		i		= tm.findAttributeEnd(content, start)
		value	:= content[start:i]

		if len(name) == 0 || len(value) == 0 {
			continue
		}

		if value[0] == '"' || value[0] == '\'' {
			expression, err := tm.parseComponentAttributeValue(strings.TrimSuffix(value[1:], value[0:1]))
			if err != nil {
				return "", fmt.Errorf("component <%s> attribute `%s`: %w", tag.name, name, err)
			}
			arguments += ` ` + strconv.Quote(name) + ` ` + expression
		} else {
			value = strings.TrimSuffix(value, "/")
			if componentNumericAttribute.MatchString(value) {
				arguments += ` ` + strconv.Quote(name) + ` ` + value
			}
		}
	}

	return arguments, nil
}

// Converts a quoted attribute value into a template expression, e.g:
//  some text      -> "some text"
//  {{ .Name }}    -> (.Name)
//  Hi {{ .Name }} -> (component_text "Hi " (.Name))
func (tm *TemplateManager) parseComponentAttributeValue(value string) (string, error) {
	parts		:= []string{}
	textStart	:= 0

	for i := 0; i < len(value); {
		end := tm.findActionEnd(value, i)
		if end < 0 {
			i++
			continue
		}

		if i > textStart {
			parts = append(parts, strconv.Quote(value[textStart:i]))
		}

		action := value[i + len(tm.delimiterLeft):end - len(tm.delimiterRight)]
		action = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(action, "- "), " -"))
		if componentControlAction.MatchString(action) {
			return "", fmt.Errorf("`%s` cannot be used here, assign the result to a variable first", action)
		}
		if len(action) > 0 && !strings.HasPrefix(action, "/*") {
			parts = append(parts, "(" + action + ")")
		}

		i			= end
		textStart	= end
	}

	if textStart < len(value) {
		parts = append(parts, strconv.Quote(value[textStart:]))
	}

	if len(parts) == 0 {
		return `""`, nil
	} else if len(parts) == 1 {
		return parts[0], nil
	}

	return "(component_text " + strings.Join(parts, " ") + ")", nil
}

// Joins the text and variables used within a single component attribute. Unset variables are ignored.
func componentText(parts ...any) string {
	text := ""
	for _, part := range parts {
		if part != nil {
			text += fmt.Sprint(part)
		}
	}

	return text
}

// Returns the position of the first character from `start` onwards that isn't whitespace
func skipWhitespace(content string, start int) int {
	for start < len(content) && strings.IndexByte(" \t\r\n", content[start]) >= 0 {
		start++
	}

	return start
}
