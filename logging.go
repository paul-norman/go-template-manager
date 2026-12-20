package templateManager

/*
Functions dedicated to logging
*/

import (
	"fmt"
)

// Logs error messages
func logError(format string, a ...any) error {
	format, a = escapeFormat(format, a)

	if consoleErrors {
		fmt.Println("\033[31m" + fmt.Sprintf(format, a...) + "\033[0m")
	}

	if haltOnErrors {
		return fmt.Errorf(format, a...)
	}

	return nil
}

// Logs an error that makes rendering impossible. Unlike other errors these are always returned.
func logFatal(err error) error {
	if consoleErrors {
		fmt.Println("\033[31m" + err.Error() + "\033[0m")
	}

	return err
}

// Prevents messages without arguments from being corrupted if they happen to contain a `%`
func escapeFormat(format string, a []any) (string, []any) {
	if len(a) == 0 {
		return "%s", []any{format}
	}

	return format, a
}

// Logs warning messages
func logWarning(format string, a ...any) error {
	format, a = escapeFormat(format, a)

	if consoleWarnings {
		fmt.Println("\033[33m" + fmt.Sprintf(format, a...) + "\033[0m")
	}

	if haltOnWarnings {
		return fmt.Errorf(format, a...)
	}

	return nil
}

// Logs informational messages
func logInformation(information string) {
	fmt.Println("\033[36m" + information + "\033[0m")
}

// Logs success messages
func logSuccess(success string) {
	fmt.Println("\033[32m" + success + "\033[0m")
}