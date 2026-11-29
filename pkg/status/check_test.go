package status

import (
	"bytes"
	"strings"
	"testing"
)

// setGOOS overrides the operating system the package believes it runs on
// for the duration of a test.
func setGOOS(t *testing.T, value string) {
	t.Helper()
	original := goos
	goos = value
	t.Cleanup(func() { goos = original })
}

func Test_SystemInfo(t *testing.T) {
	testCases := []struct {
		goos     string
		expected string
	}{
		{"windows", "Windows"},
		{"darwin", "MAC OS"},
		{"linux", "Linux"},
		{"random", "random"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.goos, func(t *testing.T) {
			setGOOS(t, testCase.goos)

			stringBuf := bytes.NewBufferString("")
			if err := SystemInfo(stringBuf); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(stringBuf.String(), "Operating System: "+testCase.expected+"\n") {
				t.Errorf("Expected %q to contain %s", stringBuf, testCase.expected)
			}
			if !strings.Contains(stringBuf.String(), "Hostname:") {
				t.Errorf("Expected %q to contain a Hostname line", stringBuf)
			}
		})
	}
}
