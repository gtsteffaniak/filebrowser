package css

import "strings"

// Allowed custom properties that may be declared or referenced.
var allowedCustomProperties = map[string]struct{}{
	"--background":              {},
	"--alt-background":          {},
	"--surfaceprimary":          {},
	"--surfacesecondary":        {},
	"--textprimary":             {},
	"--textsecondary":           {},
	"--divider":                 {},
	"--iconbackground":          {},
	"--activewhiteicon":         {},
	"--primarycolor":            {},
	"--borderradius":            {},
	"--borderwidth":             {},
	"--blue":                    {},
	"--dark-blue":               {},
	"--red":                     {},
	"--dark-red":                {},
	"--icon-red":                {},
	"--icon-orange":             {},
	"--icon-deep-orange":        {},
	"--icon-yellow":             {},
	"--icon-green":              {},
	"--icon-blue":               {},
	"--icon-violet":             {},
	"--icon-brown":              {},
	"--icon-coral":              {},
	"--icon-plum":               {},
	"--icon-tan":                {},
	"--light-gray":              {},
	"--overlay":                 {},
	"--hoveroverlay":            {},
	"--button-background":       {},
	"--button-color":            {},
	"--button-shadow":           {},
	"--button-padding-x":        {},
	"--button-padding-y":        {},
	"--button-min-width":        {},
	"--button-min-height":       {},
	"--button-width":            {},
	"--hover-transform":         {},
	"--hover-shadow":            {},
	"--action-hover-background": {},
}

var allowedProperties = map[string]propKind{
	"color":                 propColor,
	"background-color":      propColor,
	"background":            propColor,
	"border-color":          propColor,
	"outline-color":         propColor,
	"border":                propBorderShorthand,
	"border-top":            propBorderShorthand,
	"border-right":          propBorderShorthand,
	"border-bottom":         propBorderShorthand,
	"border-left":           propBorderShorthand,
	"border-width":          propLength,
	"border-top-width":      propLength,
	"border-right-width":    propLength,
	"border-bottom-width":   propLength,
	"border-left-width":     propLength,
	"border-style":          propBorderStyle,
	"border-top-style":      propBorderStyle,
	"border-right-style":    propBorderStyle,
	"border-bottom-style":   propBorderStyle,
	"border-left-style":     propBorderStyle,
	"border-radius":         propRadius,
	"border-top-left-radius":     propRadius,
	"border-top-right-radius":    propRadius,
	"border-bottom-left-radius":  propRadius,
	"border-bottom-right-radius": propRadius,
	"outline":               propBorderShorthand,
	"outline-width":         propLength,
	"outline-style":         propBorderStyle,
	"outline-offset":        propLength,
	"box-shadow":            propShadow,
	"opacity":               propNumber,
	"font-weight":           propFontWeight,
	"letter-spacing":        propLength,
	"padding":               propBox,
	"padding-top":           propLength,
	"padding-right":         propLength,
	"padding-bottom":        propLength,
	"padding-left":          propLength,
	"margin":                propBox,
	"margin-top":            propLength,
	"margin-right":          propLength,
	"margin-bottom":         propLength,
	"margin-left":           propLength,
}

type propKind int

const (
	propColor propKind = iota
	propLength
	propRadius
	propBorderStyle
	propBorderShorthand
	propShadow
	propNumber
	propFontWeight
	propBox
	propCustom
)

// allowedTypeSelectors, allowedIDs, and allowedClasses are generated from the UI scan
// (see allowed_selectors_gen.go). Regenerate with: make sync-classes

var allowedPseudos = map[string]struct{}{
	":hover": {}, ":focus": {}, ":focus-visible": {}, ":disabled": {},
	":last-child": {}, ":first-child": {}, ":root": {},
}

func isAllowedCustomProperty(name string) bool {
	_, ok := allowedCustomProperties[strings.ToLower(name)]
	return ok
}

func isAllowedClass(name string) bool {
	_, ok := allowedClasses[strings.ToLower(name)]
	return ok
}

func isAllowedID(name string) bool {
	_, ok := allowedIDs[strings.ToLower(name)]
	return ok
}

func isAllowedType(name string) bool {
	_, ok := allowedTypeSelectors[strings.ToLower(name)]
	return ok
}

func isAllowedPseudo(name string) bool {
	_, ok := allowedPseudos[strings.ToLower(name)]
	return ok
}

func customPropertyKind(name string) propKind {
	switch strings.ToLower(name) {
	case "--borderradius":
		return propRadius
	case "--borderwidth", "--button-padding-x", "--button-padding-y",
		"--button-min-width", "--button-min-height", "--button-width":
		return propLength
	case "--hover-transform":
		return propBox // specialized in compileTypedValue via name... use shadow? add propTransform
	case "--hover-shadow", "--button-shadow":
		return propShadow
	default:
		return propColor
	}
}
