package cmd

import "testing"

// Both forms `npm list -g --depth=0` draws its tree in.
const (
	sampleNpmTreeUnicode = "/usr/local/lib\n├── corepack@0.29.4\n├── @scope/tool@2.0.0\n└── npm@10.9.0\n"
	sampleNpmTreeASCII   = "C:\\Users\\dev\\AppData\\Roaming\\npm\r\n+-- corepack@0.29.4\r\n+-- @scope/tool@2.0.0\r\n`-- npm@10.9.0\r\n"
)

func TestCountNpmTopLevel(t *testing.T) {
	tests := []struct {
		name    string
		listing string
		want    int
	}{
		{"box-drawing tree", sampleNpmTreeUnicode, 3},
		{"ASCII tree of a Windows console or a non-UTF-8 locale", sampleNpmTreeASCII, 3},
		{"nothing installed, box-drawing", "/usr/local/lib\n└── (empty)\n", 0},
		{"nothing installed, ASCII", "C:\\Users\\dev\\AppData\\Roaming\\npm\r\n`-- (empty)\r\n", 0},
		{"only the prefix line", "/usr/local/lib\n", 0},
		{
			"dependencies of a deeper listing are not top-level",
			"/usr/local/lib\n+-- npm@10.9.0\n| +-- abbrev@2.0.0\n| `-- which@4.0.0\n`-- yarn@1.22.22\n", 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := countPackages(mgrNpm, tt.listing); got != tt.want {
				t.Errorf("countPackages(npm) = %d, want %d", got, tt.want)
			}
		})
	}
}
