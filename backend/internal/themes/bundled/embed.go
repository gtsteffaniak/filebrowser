package bundled

import _ "embed"

//go:embed reduce-rounded-corners.css
var ReduceRoundedCornersCSS string

const DefaultSource = "/* FileBrowser default theme */\n:root {}\n"

// The default source has no declarations, but editable themes need a valid rule.
const DefaultCompatible = `:root {
  --borderRadius: 0.85rem;
}
`

const ReduceCornersCompatible = `:root {
  --borderRadius: 0.25em;
}
`
