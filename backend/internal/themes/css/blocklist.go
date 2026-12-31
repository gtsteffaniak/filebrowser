package css

// Themes may use any CSS except what is listed here. Every other way for CSS to
// load a resource goes through url(), which compile.go restricts separately.

// blockedFunctions can load a resource, run code or read DOM attributes.
var blockedFunctions = map[string]struct{}{
	"-moz-element":       {},
	"-webkit-cross-fade": {},
	"-webkit-image-set":  {},
	"attr":               {},
	"cross-fade":         {},
	"element":            {},
	"expression":         {},
	"image":              {},
	"image-set":          {},
	"src":                {},
}

// blockedAtRules load resources from a string, or change how a file is read.
var blockedAtRules = map[string]struct{}{
	"-moz-document": {},
	"charset":       {},
	"document":      {},
	"font-face":     {},
	"import":        {},
	"namespace":     {},
}

// blockedProperties execute code in legacy browsers.
var blockedProperties = map[string]struct{}{
	"-moz-binding": {},
	"behavior":     {},
}
