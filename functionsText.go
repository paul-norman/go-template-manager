package templateManager

/*
Functions dedicated to displaying text, numbers and times in a way that is easy to read
*/

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var errDecimals = errors.New("decimals must be a number between 0 and 20")

/*
 func capsentence[T any](value T) (T, error)
Capitalises the first letter of every sentence. Does not alter any other letters or HTML tags.
If `value` is a slice, array or map it will apply this conversion to any string elements that they contain.
*/
func capsentence(value reflect.Value) (reflect.Value, error) {
	sig := "capsentence(value any)"

	value = reflectHelperUnpackInterface(value)

	if !value.IsValid() {
		err := logError(sig + " cannot accept an untyped nil value")
		return value, err
	}

	if value.Kind() != reflect.String {
		return recursiveHelper(value, reflect.ValueOf(capsentence))
	}

	runes		:= []rune(value.String())
	start		:= true
	ended		:= false
	insideTag	:= false

	for i, r := range runes {
		if insideTag {
			insideTag = r != '>'
		} else if r == '<' && i + 1 < len(runes) && (runes[i + 1] == '/' || unicode.IsLetter(runes[i + 1])) {
			insideTag = true
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start {
				runes[i] = unicode.ToTitle(r)
			}
			start, ended = false, false
		} else if r == '.' || r == '!' || r == '?' {
			ended = true
		} else if ended && unicode.IsSpace(r) {
			start = true
		}
	}

	return reflect.ValueOf(string(runes)), nil
}

/*
Displays a number of bytes as a file size (1 KB is 1024 bytes).
If `size` is a slice, array or map every item is converted.
 filesize(size int)               // Uses up to 1 decimal place
 filesize(decimals int, size int) // Uses up to `decimals` decimal places
*/
func filesize(values ...reflect.Value) (any, error) {
	sig := "filesize(decimals int, size int)"

	if len(values) < 1 || len(values) > 2 {
		err := logError(sig + " requires 1 or 2 values, %d provided", len(values))
		return "", err
	}

	decimals := 1
	if len(values) == 2 {
		var err error
		decimals, err = numberHelperDecimals(values[0])
		if err != nil {
			return "", logError(sig + " " + err.Error())
		}
	}

	return textHelper(sig, values[len(values) - 1], func(value reflect.Value) (string, bool) {
		number, ok := numberHelperParse(value)
		if !ok {
			return "", false
		}

		bytes := roundFloat(number, 0)
		if math.Abs(bytes) < 1024 {
			if math.Abs(bytes) == 1 {
				return numberHelperFormat(bytes, 0, ".", "") + " byte", true
			}
			return numberHelperFormat(bytes, 0, ".", "") + " bytes", true
		}

		units	:= []string{ "KB", "MB", "GB", "TB", "PB", "EB" }
		unit	:= 0
		size	:= bytes / 1024
		// Rounded first so that (for example) 1023.99 KB is displayed as 1 MB
		for unit < len(units) - 1 && math.Abs(roundFloat(size, uint(decimals))) >= 1024 {
			size /= 1024
			unit++
		}

		formatted := numberHelperFormat(size, decimals, ".", "")
		if strings.Contains(formatted, ".") {
			formatted = strings.TrimRight(strings.TrimRight(formatted, "0"), ".")
		}

		return formatted + " " + units[unit], true
	})
}

/*
Describes a time in relation to now, e.g. "3 hours ago", "in 2 days" or "just now".
Accepts the same types of time as the `date` function: a `time.Time`, a unix timestamp or a string in `time.RFC3339` format.
*/
func naturaltime(value any) (string, error) {
	sig := "naturaltime(time any)"

	t := time.Time{}
	switch typed := value.(type) {
		case time.Time:
			t = typed
		case *time.Time:
			if typed == nil {
				return "", logError(sig + " cannot accept a nil value")
			}
			t = *typed
		case string:
			parsed, err := time.Parse(time.RFC3339, typed)
			if err != nil {
				return "", logError(sig + " invalid RFC3339 date passed: %s", typed)
			}
			t = parsed
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			timestamp, _ := interfaceHelperConvertToInt64(typed)
			t = time.Unix(timestamp, 0)
		default:
			return "", logError(sig + " can't handle times of type %T", value)
	}

	return naturaltimeHelper(t, time.Now()), nil
}

/*
Describes time `t` in relation to `now`
*/
func naturaltimeHelper(t time.Time, now time.Time) string {
	seconds	:= now.Unix() - t.Unix() + int64(math.Round(float64(now.Nanosecond() - t.Nanosecond()) / 1e9))
	future	:= seconds < 0
	if future {
		seconds = -seconds
	}

	const (
		minute	= 60
		hour	= 60 * minute
		day		= 24 * hour
		week	= 7 * day
		year	= 31557600 // 365.25 days
		month	= year / 12
	)

	count, unit := int64(0), ""
	switch {
		case seconds < minute:		return "just now"
		case seconds < hour:		count, unit = seconds / minute, "minute"
		case seconds < day:			count, unit = seconds / hour, "hour"
		case seconds < week:		count, unit = seconds / day, "day"
		case seconds < month:		count, unit = seconds / week, "week"
		case seconds < year:		count, unit = seconds / month, "month"
		default:					count, unit = seconds / year, "year"
	}

	text := strconv.FormatInt(count, 10) + " " + unit
	if count != 1 {
		text += "s"
	}

	if future {
		return "in " + text
	}

	return text + " ago"
}

/*
Formats numbers for display by separating the thousands.
If `value` is a slice, array or map every item is converted.
 numberformat(value any)                                                 // 1234.5 -> 1,234.5
 numberformat(decimals int, value any)                                   // Rounds to a fixed number of decimal places
 numberformat(decimals int, point string, value any)                     // Customises the decimal point
 numberformat(decimals int, point string, thousands string, value any)   // Customises the thousands separator too
*/
func numberformat(values ...reflect.Value) (any, error) {
	sig := "numberformat(decimals int, point string, thousands string, value any)"

	if len(values) < 1 || len(values) > 4 {
		err := logError(sig + " requires between 1 and 4 values, %d provided", len(values))
		return "", err
	}

	decimals, separators := -1, []string{ ".", "," }
	if len(values) > 1 {
		var err error
		decimals, err = numberHelperDecimals(values[0])
		if err != nil {
			return "", logError(sig + " " + err.Error())
		}

		for i, value := range values[1:len(values) - 1] {
			value = reflectHelperUnpackInterface(value)
			if value.Kind() != reflect.String {
				err := logError(sig + " separators must be strings")
				return "", err
			}
			separators[i] = value.String()
		}
	}

	return textHelper(sig, values[len(values) - 1], func(value reflect.Value) (string, bool) {
		// Integers are formatted directly because large ones can't be accurately represented as floats
		if decimals < 1 && (value.CanInt() || value.CanUint()) {
			return numberHelperSeparate(formatValue(value), separators[0], separators[1]), true
		}

		number, ok := numberHelperParse(value)
		if !ok {
			return "", false
		}

		return numberHelperFormat(number, decimals, separators[0], separators[1]), true
	})
}

/*
 func repeat[T any](count int, value T) (T, error)
Repeats a string `count` times.
If `value` is a slice, array or map it will apply this conversion to any string elements that they contain.
*/
func repeat(count reflect.Value, value reflect.Value) (reflect.Value, error) {
	sig := "repeat(count int, value any)"

	count = reflectHelperUnpackInterface(count)
	value = reflectHelperUnpackInterface(value)

	if !value.IsValid() {
		err := logError(sig + " cannot accept an untyped nil value")
		return value, err
	}

	times, countErr := reflectHelperConvertToInt(count)
	if countErr != nil || times < 0 {
		err := logError(sig + " count must be a positive number")
		return value, err
	}

	if value.Kind() == reflect.String {
		return reflect.ValueOf(strings.Repeat(value.String(), times)), nil
	}

	return recursiveHelper(value, reflect.ValueOf(repeat), count)
}

/*
 func slugify(value any) (any, error)
Converts text into a form that is suitable for URLs and HTML ids, e.g. "Crème Brûlée!" -> "creme-brulee".
If `value` is a slice, array or map every item is converted.
*/
func slugify(value reflect.Value) (any, error) {
	return textHelper("slugify(value any)", value, func(value reflect.Value) (string, bool) {
		text, err := reflectHelperConvertToString(value)
		if err != nil {
			return "", false
		}

		slug		:= strings.Builder{}
		separate	:= false
		for _, r := range strings.ToLower(text) {
			switch {
				case r == '\'' || r == '’' || (r >= 0x0300 && r <= 0x036F):
					// Apostrophes and separate accents are part of the word
					continue
				case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
					if separate && slug.Len() > 0 {
						slug.WriteByte('-')
					}
					separate = false
					if plain, ok := slugAccents[r]; ok {
						slug.WriteString(plain)
					} else {
						slug.WriteRune(r)
					}
				default:
					separate = true
			}
		}

		return slug.String(), true
	})
}

// Lower case accented letters and their closest equivalents
var slugAccents = func() map[rune]string {
	accents := map[rune]string{ 'æ': "ae", 'œ': "oe", 'ß': "ss", 'þ': "th", 'ĳ': "ij" }
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăąǎ", "c": "çćĉċč", "d": "ďđð", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįıǐ", "j": "ĵ", "k": "ķ", 
		"l": "ĺļľŀł", "n": "ñńņňŉ", "o": "òóôõöøōŏőǒ", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűųǔ", "w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	} {
		for _, r := range accented {
			accents[r] = plain
		}
	}

	return accents
}()

/*
Converts a value to text using `convert`. Every item of a slice, array or map is converted (as the results may not be of the same type).
*/
func textHelper(sig string, value reflect.Value, convert func(reflect.Value) (string, bool)) (any, error) {
	value = listHelperUnpack(value)

	if !value.IsValid() {
		return "", logError(sig + " cannot accept an untyped nil value")
	}

	switch value.Kind() {
		case reflect.Slice, reflect.Array:
			items := make([]any, value.Len())
			for i := range items {
				item, err := textHelper(sig, value.Index(i), convert)
				if err != nil {
					return "", err
				}
				items[i] = item
			}
			return items, nil
		case reflect.Map:
			items := reflect.MakeMap(reflect.MapOf(value.Type().Key(), reflect.TypeOf((*any)(nil)).Elem()))
			iter := value.MapRange()
			for iter.Next() {
				item, err := textHelper(sig, iter.Value(), convert)
				if err != nil {
					return "", err
				}
				items.SetMapIndex(iter.Key(), reflect.ValueOf(item))
			}
			return items.Interface(), nil
	}

	text, ok := convert(value)
	if !ok {
		return "", logError(sig + " can't convert the %s: %v", value.Type(), value)
	}

	return text, nil
}

/*
Capitalises the first letter of every word and converts all others to lower case
*/
func titleHelper(text string) string {
	runes := []rune(strings.ToLower(text))
	start := 0 // Where the current word began

	for i, r := range runes {
		if i > start && (r == '\'' || r == '’') && unicode.IsLetter(runes[i - 1]) {
			// Apostrophes are part of the word, e.g. "Don't"
			continue
		}

		if !isWordCharacter(r) {
			start = i + 1
			continue
		}

		// Names such as O'Neil and D'Arcy have a second capital
		isName := i == start + 2 && i + 1 < len(runes) && unicode.IsLetter(runes[i + 1]) && !isWordCharacter(runes[i - 1]) && strings.ContainsRune("odl", unicode.ToLower(runes[start]))
		if i == start || isName {
			runes[i] = unicode.ToTitle(r)
		}
	}

	return string(runes)
}

/*
Determines if a character may be part of a word
*/
func isWordCharacter(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

/*
Gets a number from any numeric value, or a string that contains one
*/
func numberHelperParse(value reflect.Value) (float64, bool) {
	if value.Kind() == reflect.String {
		number, err := strconv.ParseFloat(strings.TrimSpace(value.String()), 64)
		return number, err == nil
	}

	if !reflectHelperIsNumeric(value) {
		return 0, false
	}
	if value.Kind() == reflect.Float32 {
		// Converted via a string so that 3.14 doesn't become 3.140000104904175
		number, err := strconv.ParseFloat(strconv.FormatFloat(value.Float(), 'g', -1, 32), 64)
		return number, err == nil
	}
	number, err := reflectHelperConvertToFloat64(value)

	return number, err == nil
}

/*
Gets a sensible number of decimal places
*/
func numberHelperDecimals(value reflect.Value) (int, error) {
	decimals, err := reflectHelperConvertToInt(reflectHelperUnpackInterface(value))
	if err != nil || decimals < 0 || decimals > 20 {
		return 0, errDecimals
	}

	return decimals, nil
}

/*
Formats a number with a fixed number of decimal places (or only those that it needs if `decimals` is negative)
*/
func numberHelperFormat(number float64, decimals int, point string, thousands string) string {
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	// Go rounds 2.5 to 2 when formatting, so round it as people expect first (very large numbers have no decimals to round)
	if decimals >= 0 && math.Abs(number) < 1e15 && decimals < 15 {
		number = roundFloat(number, uint(decimals))
	}

	formatted := strconv.FormatFloat(number, 'f', decimals, 64)
	if strings.Trim(formatted, "-0.") == "" {
		// Never display negative zero
		formatted = strings.TrimPrefix(formatted, "-")
	}

	return numberHelperSeparate(formatted, point, thousands)
}

/*
Adds separators to a number that has already been converted to a string
*/
func numberHelperSeparate(number string, point string, thousands string) string {
	sign := ""
	if strings.HasPrefix(number, "-") {
		sign, number = "-", number[1:]
	}

	whole, decimals, hasDecimals := strings.Cut(number, ".")

	separated := strings.Builder{}
	for i, digit := range whole {
		if i > 0 && (len(whole) - i) % 3 == 0 {
			separated.WriteString(thousands)
		}
		separated.WriteRune(digit)
	}

	if hasDecimals {
		return sign + separated.String() + point + decimals
	}

	return sign + separated.String()
}
