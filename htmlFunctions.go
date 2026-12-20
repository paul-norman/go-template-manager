package templateManager

/*
Versions of the functions that create HTML for use with the `html/template` engine.

That engine escapes all strings, so the tags that these functions add would be displayed as text. Here the values that they
receive are escaped first and then the result is marked as being safe. Any values already marked as safe are left as they are.
*/

import (
	HT "html/template"
	"reflect"
)

var htmlType = reflect.TypeOf(HT.HTML(""))

/*
Swaps any functions that have an HTML version. They are matched by function rather than by name so that renamed functions are
included, and custom functions that happen to use the same name are not.
*/
func getHtmlFunctions(functions map[string]any) map[string]any {
	replacements := map[uintptr]any{
		reflect.ValueOf(dl).Pointer():			htmlListFunction("dl"),
		reflect.ValueOf(nl2br).Pointer():		htmlTextFunction(nl2br),
		reflect.ValueOf(ol).Pointer():			htmlListFunction("ol"),
		reflect.ValueOf(paragraph).Pointer():	htmlTextFunction(paragraph),
		reflect.ValueOf(ul).Pointer():			htmlListFunction("ul"),
	}

	html := make(map[string]any, len(functions))
	for name, function := range functions {
		html[name] = function
		if value := reflect.ValueOf(function); value.Kind() == reflect.Func {
			if replacement, ok := replacements[value.Pointer()]; ok {
				html[name] = replacement
			}
		}
	}

	return html
}

/*
Creates the HTML version of a list function
*/
func htmlListFunction(tag string) func(reflect.Value) (HT.HTML, error) {
	return func(value reflect.Value) (HT.HTML, error) {
		list, err := listHelper(value, tag, escapeHtml)
		return HT.HTML(list), err
	}
}

/*
Creates the HTML version of a function that adds tags to strings (including any strings within slices, arrays and maps)
*/
func htmlTextFunction(function func(reflect.Value) (reflect.Value, error)) func(reflect.Value) (reflect.Value, error) {
	var convert func(value reflect.Value) (reflect.Value, error)
	convert = func(value reflect.Value) (reflect.Value, error) {
		value = reflectHelperUnpackInterface(value)

		switch value.Kind() {
			case reflect.String:
				result, err := function(reflect.ValueOf(escapeHtml(value)))
				if err != nil {
					return result, err
				}
				return reflect.ValueOf(HT.HTML(result.String())), nil
			case reflect.Slice, reflect.Array:
				items := make([]any, value.Len())
				for i := range items {
					item, err := convert(value.Index(i))
					if err != nil {
						return value, err
					}
					if item.IsValid() {
						items[i] = item.Interface()
					}
				}
				return reflect.ValueOf(items), nil
			case reflect.Map:
				items := reflect.MakeMap(reflect.MapOf(value.Type().Key(), reflect.TypeOf((*any)(nil)).Elem()))
				iter := value.MapRange()
				for iter.Next() {
					item, err := convert(iter.Value())
					if err != nil {
						return value, err
					}
					if !item.IsValid() {
						item = reflect.Zero(items.Type().Elem())
					}
					items.SetMapIndex(iter.Key(), item)
				}
				return items, nil
		}

		return function(value)
	}

	return convert
}

/*
Converts a simple value to a string that is safe to use within HTML
*/
func escapeHtml(value reflect.Value) string {
	if value.Type() == htmlType {
		return value.String()
	}

	return HT.HTMLEscapeString(formatValue(value))
}
