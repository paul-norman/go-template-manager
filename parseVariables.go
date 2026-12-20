package templateManager

/*
Functions dedicated to the parsing of variables embedded in templates (as strings) into their actual, strongly typed forms
*/

import (
	"regexp"
	"strconv"
	"strings"
)

// Regexps used by the variable parser and functions (these never change, so are shared)
var regexps = map[string]*regexp.Regexp{
	"findGoDateFormat":			regexp.MustCompile(`06|Jan|Mon|MST|15:04|3:04|04:05|\d ?(PM|pm)`),
	"findHtmlEntity":			regexp.MustCompile(`&[#a-zA-Z0-9]{0,8};`),
	"findNumericSlice":		regexp.MustCompile(`\s*([\-\d\.]+)\s*,`),
	"findBooleanSlice":		regexp.MustCompile(`(?i)\s*(true|false)\s*,`),
	"findStringSlice":			regexp.MustCompile("\\s*[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*,"),
	"findSliceSlice":			regexp.MustCompile(`\s*(\[.*?\])\s*,`),
	"findBoolBoolMap":			regexp.MustCompile(`(?i)(true|false)\s*:\s*(true|false)\s*,`),
	"findBoolNumericMap":		regexp.MustCompile(`(?i)(true|false)\s*:\s*([\-\.\d]+)\s*,`),
	"findBoolStringMap":		regexp.MustCompile("(?i)(true|false)\\s*:\\s*[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*,"),
	"findNumericBoolMap":		regexp.MustCompile(`(?i)([\-\.\d]+)\s*:\s*(true|false)\s*,`),
	"findNumericNumericMap":	regexp.MustCompile(`([\-\.\d]+)\s*:\s*([\-\.\d]+)\s*,`),
	"findNumericStringMap":	regexp.MustCompile("([\\-\\.\\d]+)\\s*:\\s*[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*,"),
	"findStringBoolMap":		regexp.MustCompile("(?i)[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*:\\s*(true|false)\\s*,"),
	"findStringNumericMap":	regexp.MustCompile("[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*:\\s*([\\-\\.\\d]+)\\s*,"),
	"findStringStringMap":		regexp.MustCompile("[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*:\\s*[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*,"),
	"findSliceMap":			regexp.MustCompile("[\"`']{1}(.*?[^\\\\])[\"`']{1}\\s*:\\s*(\\[.*?\\])\\s*,"),
}

// Determines a variable's (likely) basic type from a string representation of it
func getVariableType(value string, b ...string) (string, any) {
	bias := ""
	if len(b) > 0 {
		bias = b[0]
	}

	if strings.HasPrefix(value, "{") && strings.HasSuffix(value, "}") {
		return "map", nil
	} else if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		return "slice", nil
	} else if val, err := strconv.Atoi(value); bias != "float" && err == nil {
		return "int", val
	} else if val, err := strconv.ParseFloat(value, 64); err == nil && strings.ContainsAny(value, "0123456789") {
		// Words that Go accepts as numbers (e.g. "Infinity") must remain as strings
		return "float", val
	} else if lower := strings.ToLower(value); lower == "true" || lower == "false" {
		return "bool", lower == "true"
	}
	
	return "string", value
}

// Determines the one type that can hold every value. Mixed integers and floats are floats, other mixtures are strings.
func getCommonVariableType(values []string) string {
	common := ""
	for _, value := range values {
		typ, _ := getVariableType(value)

		if common == "" || common == typ {
			common = typ
		} else if (common == "int" && typ == "float") || (common == "float" && typ == "int") {
			common = "float"
		} else {
			return "string"
		}
	}

	return common
}

// Converts the string representation of a value to a specific type
func convertVariable[V string|int|float64|bool](value string) V {
	var converted V
	switch typed := any(&converted).(type) {
		case *string:	*typed = value
		case *int:		*typed, _ = strconv.Atoi(value)
		case *float64:	*typed, _ = strconv.ParseFloat(value, 64)
		case *bool:		*typed = strings.ToLower(value) == "true"
	}

	return converted
}

// Generic helper to parse supported map type combinations from a map of strings to a map of their actual types
func parseVariableMap[K string|int|float64|bool, V string|int|float64|bool](values map[string]string) map[K]V {
	tmp := map[K]V{}
	for key, val := range values {
		tmp[convertVariable[K](key)] = convertVariable[V](val)
	}

	return tmp
}

// Generic helper to parse supported slice types from a slice of strings to a slice of their actual type
func parseVariableSlice[V string|int|float64|bool](values []string) []V {
	tmp := []V{}
	for _, val := range values {
		tmp = append(tmp, convertVariable[V](val))
	}

	return tmp
}

// Generic helper to parse supported nested slice types from a slice of strings to a slice of their actual type
func parseNestedVariableSlice[V string|int|float64|bool](values []string) [][]V {
	tmp := [][]V{}
	for _, val := range values {
		tmp = append(tmp, parseVariableSlice[V](prepareSlice(val)))
	}

	return tmp
}

// Determines whether the keys and / or values of a string representation of a map are in quotes
func isQuotedMap(value string) (bool, bool) {
	value = strings.TrimSpace(value[1:len(value) - 1]) + ","

	keys	:= strings.ContainsAny(value[0:1], "\"'`")
	values	:= regexps["findStringStringMap"].MatchString(value) || regexps["findNumericStringMap"].MatchString(value) || regexps["findBoolStringMap"].MatchString(value)

	return keys, values
}

// Parses a string representation of a map into string values ready for type detection
func prepareMap(value string) map[string]string {
	value = value[1:len(value) - 1]
	value = value + ","
	m := make(map[string]string)

	if regexps["findStringStringMap"].MatchString(value) {
		matches := regexps["findStringStringMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = match[2]
		}

		return m
	}

	if regexps["findStringNumericMap"].MatchString(value) {
		matches := regexps["findStringNumericMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = match[2]
		}

		return m
	}

	if regexps["findStringBoolMap"].MatchString(value) {
		matches := regexps["findStringBoolMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = strings.ToLower(match[2])
		}

		return m
	}

	if regexps["findNumericStringMap"].MatchString(value) {
		matches := regexps["findNumericStringMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = match[2]
		}

		return m
	}

	if regexps["findNumericNumericMap"].MatchString(value) {
		matches := regexps["findNumericNumericMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = match[2]
		}

		return m
	}

	if regexps["findNumericBoolMap"].MatchString(value) {
		matches := regexps["findNumericBoolMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = strings.ToLower(match[2])
		}

		return m
	}

	if regexps["findBoolStringMap"].MatchString(value) {
		matches := regexps["findBoolStringMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[strings.ToLower(match[1])] = match[2]
		}

		return m
	}

	if regexps["findBoolNumericMap"].MatchString(value) {
		matches := regexps["findBoolNumericMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[strings.ToLower(match[1])] = match[2]
		}

		return m
	}

	if regexps["findBoolBoolMap"].MatchString(value) {
		matches := regexps["findBoolBoolMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[strings.ToLower(match[1])] = strings.ToLower(match[2])
		}

		return m
	}

	/* 
	if regexps["findSliceMap"].MatchString(value) {
		matches := regexps["findSliceMap"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			m[match[1]] = match[2] 
		}
	}
	*/

	return m
}

// Parses a string representation of a slice of booleans into a slice of strings ready for type detection
func prepareBooleanSlice(value string) []string {
	value = value + ","
	slice := []string{}

	if regexps["findBooleanSlice"].MatchString(value) {
		matches := regexps["findBooleanSlice"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			slice = append(slice, strings.ToLower(match[1]))
		}
	}

	return slice
}

// Parses a string representation of a slice of numbers into a slice of strings ready for type detection
func prepareNumericSlice(value string) []string {
	value = value + ","
	slice := []string{}

	if regexps["findNumericSlice"].MatchString(value) {
		matches := regexps["findNumericSlice"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			slice = append(slice, match[1])
		}
	}

	return slice
}

// Parses a string representation of a slice into a slice of string values ready for type detection
func prepareSlice(value string) []string {
	value = strings.TrimSpace(value[1:len(value) - 1])
	var values = []string{}

	if len(value) == 0 {
		return values
	}

	if value[0:1] == "[" {
		values = prepareSliceSlice(value)
	} else if strings.Contains(value, `"`) || strings.Contains(value, `'`) || strings.Contains(value, "`") {
		values = prepareStringSlice(value)
	} else {
		values = prepareNumericSlice(value)
	}

	if len(values) == 0 {
		values = prepareBooleanSlice(value)
	}

	return values
}

// Parses a string representation of a slice of slices into a slice of strings ready for type detection
func prepareSliceSlice(value string) []string {
	value = value + ","
	slice := []string{}

	if regexps["findSliceSlice"].MatchString(value) {
		matches := regexps["findSliceSlice"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			slice = append(slice, match[1])
		}
	}

	return slice
}

// Parses a string representation of a slice of strings into an actual slice of strings ready for type detection
func prepareStringSlice(value string) []string {
	value = value + ","
	slice := []string{}

	if regexps["findStringSlice"].MatchString(value) {
		matches := regexps["findStringSlice"].FindAllStringSubmatch(value, -1)
		for _, match := range matches {
			val := strings.Replace(match[1], "\\`", "`", -1)
			val = strings.Replace(val, `\"`, `"`, -1)
			val = strings.Replace(val, "\\'", "'", -1)

			slice = append(slice, val)
		}
	}

	return slice
}