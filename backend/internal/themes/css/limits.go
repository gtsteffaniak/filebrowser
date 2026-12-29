package css

const (
	PolicyVersion = 1

	MaxSourceBytes     = 120 * 1024
	MaxCompiledBytes   = 120 * 1024
	MaxCompressedBytes = 128 * 1024

	MaxRules            = 80
	MaxSelectorsPerRule = 8
	MaxCompounds        = 4
	MaxDeclarations     = 40
	MaxSelectorTokens   = 24
)
