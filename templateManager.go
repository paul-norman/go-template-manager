/*
Package templateManager simplifies the use of Go's standard library `text/template` for use with HTML templates. 
It DOES NOT use the `html/template` package to avoid over-zealous HTML escaping (good for security, terrible for usability).

It automates the process of choosing which files to group together for parsing, and builds a cache of each entry 
template file complete with all of its dependencies.

It does this by allowing files to "extend" their layout templates without manually specifying all bundle files (or 
including everything via the built-in `template` function. Instead it adds a new tag:

 {{ extends "layouts/main.html" }}

which automatically defines the specified file as part of the bundle. It can then follow all instances of the template 
tag in these two files until all files are in the bundle. This ensures that only the correct blocks exist.

It also defines a second new tag to allow VERY basic variables to be defined within the templates themself and allows them to be overridden via 
a simple hierarchy:

 {{ var "int1" }} 123 {{ end }}

templateManager also comes with a small set of extra convenience functions which may be used or ignored.
*/
package templateManager

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	HT "html/template"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/paul-norman/go-template-manager/fsWalk"
)

// Holds all templates and variables along with all required settings
type TemplateManager struct {
	templateType			string
	templates 				map[string]*Template
	params					map[string]map[string]any // Set in Go via `AddParam`
	templateParams			map[string]map[string]any // Set in the template files via `var`
	descendants				map[string][]string
	componentDirectories	[]string
	components				map[string]string
	delimiterLeft			string
	delimiterRight			string
	fileSystem				http.FileSystem
	directory				string
	extensions				[]string
	excludedDirectories		[]string
	functions				map[string]any
	missingKey				string
	regexps					map[string]*regexp.Regexp // Depend upon the delimiters, so are unique to each instance
	mutex					sync.RWMutex
	debug					bool
	reload					bool
	parsed					bool
}

// Convenience type allowing any variables types to be passed in
type Params map[string]any

// Creates a new `TemplateManager` struct instance
func Init(directory string, extensions ...string) *TemplateManager {
	templateManager := &TemplateManager{
		templateType:			"text",
		templates:				make(map[string]*Template),
		params:					make(map[string]map[string]any),
		templateParams:			make(map[string]map[string]any),
		descendants:			make(map[string][]string),
		componentDirectories:	[]string{"components"},
		components:				make(map[string]string),
		delimiterLeft:			"{{",
		delimiterRight:			"}}",
		directory:				directory,
		extensions:				extensions,
		excludedDirectories:	[]string{"layouts", "partials", "components"},
		functions:				make(map[string]any),
		missingKey:				"zero",
		debug:					false,
		reload:					false,
		parsed:					false,
	}

	templateManager.initRegexps()
	templateManager.addDefaultFunctions()

	return templateManager
}

// Creates a new `TemplateManager` struct instance using an embedded filesystem
func InitEmbed(fileSystem embed.FS, directory string, extensions ...string) *TemplateManager {
	templateManager := Init(directory, extensions...)
	templateManager.fileSystem = http.FS(fileSystem)

	return templateManager
}

// Attempts to automatically configure a `TemplateManager` instance
func AutomaticInit() (*TemplateManager, error) {
	scan, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	templateDirectory := ""
	templateExtension := ""
	allowedExtensions := []string{".go.html", ".go.tmpl", ".go.tpl", ".tmpl.html", ".go.tpl", ".html.tmpl", ".html.tpl", ".html", ".tmpl", ".tpl", ".gohtml", ".gotmpl", ".gotpl", ".thtml", ".htm"}

	err = filepath.WalkDir(scan, func(path string, info fs.DirEntry, err error) error {
		if err != nil || info == nil {
			return err
		}

		if path == scan {
			return nil
		}

		if info.IsDir() {
			return nil
		}

		name, err := cleanPath(path, scan)
		if err != nil {
			return err
		}

		if strings.HasPrefix(name, "templates/") || strings.HasPrefix(name, "views/") {
			extension, err := hasExtension(name, allowedExtensions)
			if err == nil {
				templateDirectory	= strings.Split(name, "/")[0]
				templateExtension	= extension
				return io.EOF
			}
		} else if strings.Contains(name, "/") {
			return filepath.SkipDir
		}

		return nil
	})
	if err != nil && err != io.EOF {
		return nil, err
	}

	if len(templateDirectory) < 1 {
		return nil, fmt.Errorf("templates were not manually initialised and automatic detection failed")
	}

	return Init(templateDirectory, templateExtension), nil
}

// Adds a custom function for use in all templates within the instance of `TemplateManager`
func (tm *TemplateManager) AddFunction(name string, function any) *TemplateManager {
	tm.mutex.Lock()
	tm.functions[name] = function
	tm.mutex.Unlock()

	return tm
}

// Adds multiple custom functions for use in all templates within the instance of `TemplateManager`
// Function names are the map keys.
func (tm *TemplateManager) AddFunctions(functions map[string]any) *TemplateManager {
	tm.mutex.Lock()
	for name, function := range functions {
		tm.functions[name] = function
	}
	tm.mutex.Unlock()

	return tm
}

// Adds multiple directories that contain components.
// (Must be within the templates directory)
func (tm *TemplateManager) AddComponentDirectories(directories []string) *TemplateManager {
	for _, directory := range directories {
		tm.AddComponentDirectory(directory)
	}

	return tm
}

// Adds a directory that contains components.
// (Must be within the templates directory)
func (tm *TemplateManager) AddComponentDirectory(directory string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if !slices.Contains(tm.componentDirectories, directory) {
		tm.componentDirectories = append(tm.componentDirectories, directory)
	}

	return tm
}

// Adds a single variable (`name`) with value `value` that will always be available in the `templateName` template
func (tm *TemplateManager) AddParam(templateName string, name string, value any) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if _, ok := tm.params[templateName]; !ok {
		tm.params[templateName] = make(Params)
	}

	tm.params[templateName][name] = value

	return tm
}

// Adds several variables (`params`) that will always be available in the `templateName` template
func (tm *TemplateManager) AddParams(templateName string, params Params) *TemplateManager {
	for name, param := range params {
		tm.AddParam(templateName, name, param)
	}

	return tm
}

// Sets the delimiters used by `text/template` (Default: "{{" and "}}")
func (tm *TemplateManager) Delimiters(left string, right string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	tm.delimiterLeft	= left
	tm.delimiterRight	= right
	tm.initRegexps()

	return tm
}

// Enable debugging of the template build process
func (tm *TemplateManager) Debug(debug bool) *TemplateManager {
	tm.debug = debug

	if debug {
		consoleErrors	= true
		consoleWarnings	= true
	}

	return tm
}

// Excludes multiple directories from the build scanning process (which only wants entry files).
// This does not prevent files in these directories from being included via `template`.
// Typically, directories containing base layouts and partials should be excluded.
func (tm *TemplateManager) ExcludeDirectories(directories []string) *TemplateManager {
	for _, directory := range directories {
		tm.ExcludeDirectory(directory)
	}

	return tm
}

// Exclude a directory from the build scanning process (which only wants entry files).
// This does not prevent files in this directory from being included via `template`.
// Typically, directories containing base layouts and partials should be excluded.
func (tm *TemplateManager) ExcludeDirectory(directory string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if !slices.Contains(tm.excludedDirectories, directory) {
		tm.excludedDirectories = append(tm.excludedDirectories, directory)
	}

	return tm
}

// Allows the `text/template` Option `missingkey` to be customised.
// This setting controls what happens when an unset value is printed (i.e. {{ .Unset }}).
// Valid Options: 
// "default", "invalid" (output: "<no value>"), "zero" (output: "") or "error" (halts execution)
func (tm *TemplateManager) MissingKey(option string) *TemplateManager {
	if option == "default" || option == "invalid" || option == "zero" || option == "error" {
		tm.missingKey = option
	}

	return tm
}

// Replaces standard `text/template` functions with the `TemplateManager` alternatives
func (tm *TemplateManager) OverloadFunctions() *TemplateManager {
	tm.AddFunctions(getOverloadFunctions())

	return tm
}

// Triggers scanning of files and bundling of all templates
func (tm *TemplateManager) Parse() error {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if tm.parsed {
		return nil
	}

	if tm.debug {
		logWarning("Parsing all components...")
	}

	// Discard anything left by a previous attempt that failed
	tm.templates		= make(map[string]*Template)
	tm.templateParams	= make(map[string]map[string]any)
	tm.descendants		= make(map[string][]string)
	tm.components		= make(map[string]string)

	err := tm.parseComponents()
	if err != nil {
		return err
	}

	if tm.debug {
		logWarning("Parsing all templates...")
	}

	walk := func(path string, info fs.DirEntry, err error) error {
		if err != nil || info == nil {
			return err
		}

		_, err = hasExtension(path, tm.extensions)
		if err != nil {
			return nil
		}

		if info.IsDir() {
			return nil
		}

		name, _ := cleanPath(path, tm.directory)

		for _, excludedDirectory := range tm.excludedDirectories {
			if strings.HasPrefix(name, excludedDirectory + "/") {
				return nil
			}
		}

		tm.templates[name] = tm.configureNewTemplate(NewTemplate(tm.templateType, ""))
		err = tm.parseFileDependencies(path, name, tm.directory, tm.templates[name])
		if err != nil {
			return err
		}

		return nil
	}

	if tm.fileSystem != nil {
		err = fsWalk.WalkDir(tm.fileSystem, tm.directory, walk)
	} else {
		err = filepath.WalkDir(tm.directory, walk)
	}

	if err == nil {
		tm.parsed = true

		if tm.debug {
			logSuccess("All templates parsed and ready to use")
		}
	}

	return err
}

// Enable re-rebuilding of the template bundle upon every page load (for development)
func (tm *TemplateManager) Reload(reload bool) *TemplateManager {
	tm.mutex.Lock()
	tm.reload = reload
	tm.mutex.Unlock()

	return tm
}

// Removes all functions currently assigned to the instance of `TemplateManager`.
// Useful if you do not want the default functions included
func (tm *TemplateManager) RemoveAllFunctions() *TemplateManager {
	tm.mutex.Lock()
	tm.functions = make(map[string]any)
	tm.mutex.Unlock()

	return tm
}

// Removes multiple directories that contain components from component parsing.
func (tm *TemplateManager) RemoveComponentDirectories(directories []string) *TemplateManager {
	for _, directory := range directories {
		tm.RemoveComponentDirectory(directory)
	}

	return tm
}

// Removes a directory that contains components from component parsing.
func (tm *TemplateManager) RemoveComponentDirectory(directory string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if index := slices.Index(tm.componentDirectories, directory); index >= 0 {
		tm.componentDirectories = slices.Delete(tm.componentDirectories, index, index + 1)
	}

	return tm
}

// Removes a directory that was previously excluded to allow it to feature in the build scanning process (which only wants entry files).
func (tm *TemplateManager) RemoveExcludedDirectory(directory string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if index := slices.Index(tm.excludedDirectories, directory); index >= 0 {
		tm.excludedDirectories = slices.Delete(tm.excludedDirectories, index, index + 1)
	}

	return tm
}

// Removes the function named (does not affect built-in `template/text` functions)
func (tm *TemplateManager) RemoveFunction(name string) *TemplateManager {
	tm.mutex.Lock()
	delete(tm.functions, name)
	tm.mutex.Unlock()

	return tm
}

// Removes the functions named (does not affect built-in `template/text` functions)
func (tm *TemplateManager) RemoveFunctions(names []string) *TemplateManager {
	tm.mutex.Lock()
	for _, name := range names {
		delete(tm.functions, name)
	}
	tm.mutex.Unlock()

	return tm
}

// Replaces standard `text/template` functions with the `TemplateManager` alternatives
func (tm *TemplateManager) RemoveOverloadFunctions() *TemplateManager {
	names := getOverloadFunctions()
	tm.mutex.Lock()
	for name := range names {
		delete(tm.functions, name)
	}
	tm.mutex.Unlock()

	return tm
}

// Allows any `TemplateManager` function to be renamed
func (tm *TemplateManager) RenameFunction(current string, new string) *TemplateManager {
	tm.mutex.Lock()
	defer tm.mutex.Unlock()

	if fn, ok := tm.functions[current]; ok {
		delete(tm.functions, current)
		tm.functions[new] = fn
	}

	return tm
}

// Allows multiple `TemplateManager` functions to be renamed at once
func (tm *TemplateManager) RenameFunctions(functions map[string]string) *TemplateManager {
	for current, new := range functions {
		tm.RenameFunction(current, new)
	}

	return tm
}

// Executes a single template (`name`)
// Nothing is written to `writer` if an error occurs, and any error that prevents rendering is always returned.
func (tm *TemplateManager) Render(name string, params Params, writer io.Writer) error {
	tmpl, params, err := tm.prepareRender(name, params)
	if err != nil {
		return logFatal(err)
	}

	buf := &bytes.Buffer{}
	err = tmpl.Execute(buf, params)
	if err != nil {
		return logFatal(fmt.Errorf("FATAL: %w", err))
	}

	_, err = buf.WriteTo(writer)
	return err
}

// Sets whether `TemplateManager` should use the `text/template` package or the `html/template` package
func (tm *TemplateManager) TemplateEngine(engine string) *TemplateManager {
	engine = strings.ToLower(engine)
	if engine == "text" || engine == "text/template" {
		tm.templateType = "text"
	} else if engine == "html" || engine == "html/template" {
		tm.templateType = "html"
	} else {
		panic("invalid template engine chosen: " + engine)
	}

	return tm
}

// Finds the template bundle and all parameters required by `Render` (parsing the files first if necessary)
func (tm *TemplateManager) prepareRender(name string, params Params) (*Template, Params, error) {
	tm.mutex.RLock()
	parsed, reload := tm.parsed, tm.reload
	tm.mutex.RUnlock()

	if !parsed {
		err := tm.Parse()
		if err != nil {
			return nil, nil, err
		}
	}

	if reload {
		tm.mutex.Lock()
		err := tm.reParseIndividualTemplate(tm.directory + "/" + name)
		tm.mutex.Unlock()
		if err != nil {
			return nil, nil, err
		}
	}

	tm.mutex.RLock()
	defer tm.mutex.RUnlock()

	tmpl, err := tm.find(name)
	if err != nil {
		return nil, nil, err
	}

	return tmpl, tm.buildParams(name, params), nil
}

// Adds the default functions to the `TemplateManager` instance
func (tm *TemplateManager) addDefaultFunctions() *TemplateManager {
	tm.AddFunctions(getDefaultFunctions())

	return tm
}

// Adds a `descendant` template to the `templateName` bundle
func (tm *TemplateManager) addDescendant(templateName string, descendant string) *TemplateManager {
	if _, ok := tm.descendants[templateName]; !ok {
		tm.descendants[templateName] = []string{}
	}
	tm.descendants[templateName] = append(tm.descendants[templateName], descendant)

	return tm
}

// Readies the parameters for a single template using nested variables from descendants
// Uses a simple hierarchy to determine which should be included
func (tm *TemplateManager) buildParams(name string, params Params) Params {
	var descendants = []string{name}
	if dependencies, ok := tm.descendants[name]; ok {
		descendants = append(descendants, dependencies...)
	}

	// Copied so that the caller's own map is never altered
	merged := make(Params, len(params))
	for key, value := range params {
		merged[key] = value
	}

	for _, descendant := range descendants {
		for key, value := range tm.getFileParams(descendant) {
			if _, ok := merged[key]; !ok {
				merged[key] = value
			}
		}
	}

	return merged
}

// Gets all variables assigned to a single file. Those set in the file itself take priority over those set in Go.
func (tm *TemplateManager) getFileParams(name string) map[string]any {
	params := make(map[string]any)
	for key, value := range tm.params[name] {
		params[key] = value
	}
	for key, value := range tm.templateParams[name] {
		params[key] = value
	}

	return params
}

// Finds an individual template bundle from the `TemplateManager`
func (tm *TemplateManager) find(file string) (*Template, error) {
	if tmpl, ok := tm.templates[file]; ok {
		tmpl = tmpl.Lookup(file)
		if tmpl == nil {
			return nil, fmt.Errorf("template %s not found", file)
		}

		return tmpl, nil
	}

	return nil, fmt.Errorf("template %s not found", file) 
}

// Initialises the regexps required by the file scanning
func (tm *TemplateManager) initRegexps() {
	left	:= regexp.QuoteMeta(tm.delimiterLeft)
	right	:= regexp.QuoteMeta(tm.delimiterRight)

	tm.regexps = map[string]*regexp.Regexp{
		"findVars":			regexp.MustCompile("(?s)\\s*" + left + "(?:- )?(?:\\/\\*)?\\s*var\\s*[\"`]{1}\\s*([^\"]+)\\s*[\"`]{1}.*?" + right + "\\s*(.*?)\\s*" + left + "\\s*end\\s*(?:\\*\\/)?(?: -)?" + right + "\\s*"),
		"findExtends":		regexp.MustCompile("^\\s*" + left + "(?:- )?(?:\\/\\*)?\\s*extends\\s*[\"`]{1}([^\"`]+)[\"`]{1}\\s*(?:\\*\\/)?(?: -)?" + right + "\\s*"),
		"findTemplates":	regexp.MustCompile(left + "\\-?\\s*template\\s*[\"`]{1}([^\"`]+)[\"`]{1}.*?\\-?" + right),
		"findDefines":		regexp.MustCompile(left + "\\-?\\s*(?:define|block)\\s*[\"`]{1}([^\"`]+)[\"`]{1}"),
	}
}

// Re-parses an individual template file (if reload is enabled)
func (tm *TemplateManager) reParseIndividualTemplate(path string) error {
	name, err := cleanPath(path, tm.directory)
	if err != nil {
		return err
	}

	tm.descendants[name] = []string{}

	if tm.debug {
		logWarning("Re-Parsing: %s (Path: %s)\n", name, path)
	}

	tmpl := tm.configureNewTemplate(NewTemplate(tm.templateType, ""))
	err = tm.parseFileDependencies(path, name, tm.directory, tmpl)
	if err != nil {
		return err
	}
	tm.templates[name] = tmpl

	return nil
}

// Finds all component files. Component directories that don't exist are ignored.
func (tm *TemplateManager) parseComponents() error {
	walk := func(path string, info fs.DirEntry, err error) error {
		if err != nil || info == nil {
			return err
		}

		extension, err := hasExtension(path, tm.extensions)
		if err != nil {
			return nil
		}

		if info.IsDir() {
			return nil
		}

		componentPath, _	:= cleanPath(path, tm.directory)
		index				:= strings.LastIndex(componentPath, "/")
		name				:= stripExtension(componentPath[index + 1:], extension)

		tm.components[name] = componentPath

		return nil
	}

	for _, componentDirectory := range tm.componentDirectories {
		var err error
		if tm.fileSystem != nil {
			err = fsWalk.WalkDir(tm.fileSystem, tm.directory + "/" + componentDirectory, walk)
		} else {
			err = filepath.WalkDir(tm.directory + "/" + componentDirectory, walk)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	if tm.debug {
		logSuccess("All components parsed and ready to use")
	}

	return nil
}

// Handles parsing an individual file
func (tm *TemplateManager) parseFileDependencies(path string, name string, directory string, tmpl *Template) error {
	dependencies, err := tm.getFileDependencies(path, directory)
	if err != nil {
		return err
	}

	for _, dependency := range dependencies {
		dependencyName, err := cleanPath(dependency, directory)
		if err != nil {
			return err
		}

		err = tm.addTemplate(dependency, dependencyName, directory, tmpl)
		if err != nil {
			return err
		}

		tm.addDescendant(name, dependencyName)
	}

	err = tm.addTemplate(path, name, directory, tmpl)
	if err != nil {
		return err
	}
	
	if tm.debug {
		logInformation(fmt.Sprintf("Parsed template: %s (Path: %s)\n", name, path))

		if len(dependencies) > 0 {
			logInformation("\tDependencies:")
			for _, dependency := range dependencies {
				dependencyName, _ := cleanPath(dependency, directory)
				fmt.Printf("\t\tTemplate: %s (Path: %s)\n", dependencyName, dependency)
			}
		}
		
		var vars = ""
		var descendants = []string{name}
		if dependencies, ok := tm.descendants[name]; ok {
			descendants = append([]string{name}, dependencies...)
		}
		for _, descendant := range descendants {
			if templateParams := tm.getFileParams(descendant); len(templateParams) > 0 {
				vars = vars + fmt.Sprintf("\t\tSet in: %s\n", descendant)
				keys := []string{}
  
				for k := range templateParams{
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					vars = vars + fmt.Sprintf("\t\t\t%s (%T) = %v\n", k, templateParams[k], templateParams[k])
				}
			}
		}
		if len(vars) > 0 {
			logInformation("\tVariables:")
			fmt.Print(vars)
		}
	}

	return nil
}

// Configures a `template.Template` instance to use the `TemplateManager` settings
func (tm *TemplateManager) configureNewTemplate(tmpl *Template) *Template {
	tmpl.Delims(tm.delimiterLeft, tm.delimiterRight)
	tmpl.Option("missingkey=" + tm.missingKey)
	if tmpl.Type() == "html" {
		tmpl.Funcs(getHtmlFunctions(tm.functions))
	} else {
		tmpl.Funcs(tm.functions)
	}
	tmpl.Funcs(map[string]any {
		"render": func(template any, args ...any) (any, error) {
			var data any = nil
			if len(args) > 0 {
				data = args[0]
			}

			name := ""
			switch typed := template.(type) {
				case nil:
					// A component that doesn't wrap anything
					return "", nil
				case *componentContent:
					name = typed.name
					data = typed.getData(args...)
				default:
					name = fmt.Sprint(template)
			}

			buf := &bytes.Buffer{}
			err := tmpl.ExecuteTemplate(buf, name, data)
			if err != nil {
				return "", logError("render(template string, data any) " + err.Error())
			}
			if tmpl.Type() == "html" {
				// Already escaped by `html/template`, so must not be escaped again
				return HT.HTML(buf.String()), nil
			}
			return buf.String(), nil
		},
		// Used by components, so must exist even if the standard functions are removed or renamed
		blankFunction:			blankIfMissing,
		"component_collection":	collection,
		"component_content":	newComponentContent,
		"component_list":		list,
		"component_text":		componentText,
	})

	return tmpl
}

// Adds the file contents to the bundle
func (tm *TemplateManager) addTemplate(path string, name string, directory string, tmpl *Template) error {
	contents, err := tm.getFileContents(path, directory, nil)
	if err != nil {
		return err
	}

	into := tm.configureNewTemplate(tmpl.NewSubTemplate(name))

	for _, content := range contents {
		_, err := into.Parse(content)
		if err != nil {
			return err
		}
	}

	if tm.missingKey == "zero" {
		tmpl.HideMissingValues()
	}

	return nil
}

// Reads a file's contents and gets any extended templates too.
// `children` holds the files that led to this one by extending it.
func (tm *TemplateManager) getFileContents(path string, directory string, children []string) ([]string, error) {
	if slices.Contains(children, path) {
		return []string{}, fmt.Errorf("template %s cannot extend itself", path)
	}

	buffer, err := fsWalk.ReadFile(path, tm.fileSystem)
	if err != nil {
		return []string{}, err
	}
	content  := string(buffer)
	contents := []string{}

	name, err := cleanPath(path, directory)
	if err != nil {
		return []string{}, err
	}

	// Files may be read many times, so always start afresh in case they have changed
	tm.templateParams[name] = make(map[string]any)
	for _, match := range tm.regexps["findVars"].FindAllStringSubmatch(content, -1) {
		content = strings.Replace(content, match[0], "", 1)
		if _, ok := tm.templateParams[name][match[1]]; !ok {
			tm.parseVariable(name, match[1], match[2])
		}
	}

	if match := tm.regexps["findExtends"].FindStringSubmatch(content); match != nil {
		content = strings.Replace(content, match[0], "", 1)
		contents, err = tm.getFileContents(directory + "/" + match[1], directory, append(children, path))
		if err != nil {
			return []string{}, err
		}
	}

	content, defines, err := tm.expandComponents(content, directory, nil, nil)
	if err != nil {
		return []string{}, fmt.Errorf("%s: %w", name, err)
	}

	return append(contents, defines + content), nil
}

// Recursively finds all file dependencies
func (tm *TemplateManager) getFileDependencies(path string, directory string) ([]string, error) {
	visited	:= map[string]bool{path: true}
	defined	:= map[string]bool{}
	missing	:= map[string]error{}

	dependencies, err := tm.scanFileDependencies(path, directory, visited, defined, missing)
	if err != nil {
		return []string{}, err
	}

	// The `template` action may also use blocks that were defined within the files, which have no file of their own
	found := []string{}
	for _, dependency := range dependencies {
		err, isMissing := missing[dependency]
		if !isMissing {
			found = append(found, dependency)
		} else if !defined[dependency] {
			return []string{}, err
		}
	}

	return found, nil
}

// Finds the dependencies of a single file and then those of each dependency in turn.
// Each file is only visited once, so templates may safely include themselves.
func (tm *TemplateManager) scanFileDependencies(path string, directory string, visited map[string]bool, defined map[string]bool, missing map[string]error) ([]string, error) {
	buffer, err := fsWalk.ReadFile(path, tm.fileSystem)
	if err != nil {
		return []string{}, err
	}
	content := string(buffer)

	for _, match := range tm.regexps["findDefines"].FindAllStringSubmatch(content, -1) {
		defined[directory + "/" + match[1]] = true
	}

	dependencies := []string{}
	extends := ""
	if match := tm.regexps["findExtends"].FindStringSubmatch(content); match != nil {
		extends = directory + "/" + match[1]
		if !visited[extends] {
			visited[extends] = true
			dependencies = append(dependencies, extends)
		}
	}

	for _, match := range tm.regexps["findTemplates"].FindAllStringSubmatch(content, -1) {
		dependency := directory + "/" + match[1]
		if !visited[dependency] {
			visited[dependency] = true
			dependencies = append(dependencies, dependency)
		}
	}

	for _, dependency := range slices.Clone(dependencies) {
		subDependencies, err := tm.scanFileDependencies(dependency, directory, visited, defined, missing)
		if err != nil {
			if dependency == extends {
				return []string{}, err
			}
			missing[dependency] = err
			continue
		}
		dependencies = append(dependencies, subDependencies...)
	}

	return dependencies, nil
}

// Sets the value of a variable that was declared in a template file
func (tm *TemplateManager) setTemplateParam(template string, name string, value any) {
	tm.templateParams[template][name] = value
}

// Parses a variable declared in a template file
// (this system is very limited to preserve actual types / avoid interfaces and reflection)
func (tm *TemplateManager) parseVariable(template string, name string, value string) {
	t, val := getVariableType(value)

	switch t {
		case "map": tm.parseVariableMap(template, name, value)
		case "slice": tm.parseVariableSlice(template, name, value)
		case "int": tm.setTemplateParam(template, name, val.(int))
		case "float": tm.setTemplateParam(template, name, val.(float64))
		case "bool": tm.setTemplateParam(template, name, val.(bool))
		case "string": tm.setTemplateParam(template, name, val.(string))
	}
}

// Parses a map variable declared in a template file
// (this system is very limited to preserve actual types / avoid interfaces and reflection)
func (tm *TemplateManager) parseVariableMap(template string, name string, value string) {
	values := prepareMap(value)

	if len(values) == 0 {
		tm.setTemplateParam(template, name, values)
		return
	}

	keys	:= make([]string, 0, len(values))
	items	:= make([]string, 0, len(values))
	for key, item := range values {
		keys	= append(keys, key)
		items	= append(items, item)
	}

	tK, tV := getCommonVariableType(keys), getCommonVariableType(items)

	// Anything in quotes is always a string, even if it looks like a number
	quotedKeys, quotedValues := isQuotedMap(value)
	if quotedKeys {
		tK = "string"
	}
	if quotedValues {
		tV = "string"
	}

	switch tK + tV {
		case "stringstring": 
			tm.setTemplateParam(template, name, parseVariableMap[string, string](values))
		case "stringint":
			tm.setTemplateParam(template, name, parseVariableMap[string, int](values))
		case "stringfloat":
			tm.setTemplateParam(template, name, parseVariableMap[string, float64](values))
		case "stringbool":
			tm.setTemplateParam(template, name, parseVariableMap[string, bool](values))
		case "intstring": 
			tm.setTemplateParam(template, name, parseVariableMap[int, string](values))
		case "intint":
			tm.setTemplateParam(template, name, parseVariableMap[int, int](values))
		case "intfloat":
			tm.setTemplateParam(template, name, parseVariableMap[int, float64](values))
		case "intbool":
			tm.setTemplateParam(template, name, parseVariableMap[int, bool](values))
		case "floatstring": 
			tm.setTemplateParam(template, name, parseVariableMap[float64, string](values))
		case "floatint":
			tm.setTemplateParam(template, name, parseVariableMap[float64, int](values))
		case "floatfloat":
			tm.setTemplateParam(template, name, parseVariableMap[float64, float64](values))
		case "floatbool":
			tm.setTemplateParam(template, name, parseVariableMap[float64, bool](values))
		case "boolstring": 
			tm.setTemplateParam(template, name, parseVariableMap[bool, string](values))
		case "boolint":
			tm.setTemplateParam(template, name, parseVariableMap[bool, int](values))
		case "boolfloat":
			tm.setTemplateParam(template, name, parseVariableMap[bool, float64](values))
		case "boolbool":
			tm.setTemplateParam(template, name, parseVariableMap[bool, bool](values))
	}
}

// Parses a slice variable declared in a template file.
// Empty slices are string slices.
// (this system is very limited to preserve actual types / avoid interfaces and reflection)
func (tm *TemplateManager) parseVariableSlice(template string, name string, value string) {
	values := prepareSlice(value)

	if len(values) == 0 {
		tm.setTemplateParam(template, name, values)
		return
	}

	t		:= getCommonVariableType(values)
	nested	:= strings.HasPrefix(strings.TrimSpace(value[1:]), "[")

	// Anything in quotes is always a string, even if it looks like a number
	quoted := strings.ContainsAny(value, "\"'`")

	if nested {
		nestedValues := []string{}
		for _, nestedValue := range values {
			nestedValues = append(nestedValues, prepareSlice(nestedValue)...)
		}

		nestedType := getCommonVariableType(nestedValues)
		if quoted {
			nestedType = "string"
		}

		switch nestedType {
			case "int":
				tm.setTemplateParam(template, name, parseNestedVariableSlice[int](values))
			case "float":
				tm.setTemplateParam(template, name, parseNestedVariableSlice[float64](values))
			case "bool":
				tm.setTemplateParam(template, name, parseNestedVariableSlice[bool](values))
			default:
				tm.setTemplateParam(template, name, parseNestedVariableSlice[string](values))
		}
		return
	}

	if quoted {
		t = "string"
	}

	switch t {
		case "int":
			tm.setTemplateParam(template, name, parseVariableSlice[int](values))
		case "float":
			tm.setTemplateParam(template, name, parseVariableSlice[float64](values))
		case "bool":
			tm.setTemplateParam(template, name, parseVariableSlice[bool](values))
		default:
			tm.setTemplateParam(template, name, values)
	}
}

// Check that the template file has a standard file extension
func hasExtension(file string, allowedExtensions []string) (string, error) {
	for _, extension := range allowedExtensions {
		if strings.HasSuffix(file, extension) {
			return extension, nil
		}
	}

	return "", fmt.Errorf("no match")
}

// Cleans a file path to be relative
func cleanPath(path string, directory string) (string, error) {
	file, err := filepath.Rel(directory, path)
	if err != nil {
		return "", err
	}

	return filepath.ToSlash(file), nil
}

// Removes the extension from a file
func stripExtension(file string, extensions ...string) string {
	extension := "."
	if len(extensions) > 0 {
		extension = extensions[0]
	}

	index := strings.LastIndex(file, extension)
	return file[:index] 
}