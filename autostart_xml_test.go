package main

import (
	"strings"
	"testing"
)

func TestBuildAutoStartTaskXML(t *testing.T) {
	xmlStr, err := buildAutoStartTaskXML(`C:\App & Test\<Bin>\MemoryOptimizer.exe`)
	if err != nil {
		t.Fatalf("buildAutoStartTaskXML error = %v", err)
	}

	required := []string{
		`&amp;`,
		`&lt;Bin&gt;`,
		`<RunLevel>HighestAvailable</RunLevel>`,
		`<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>`,
		`<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>`,
		`<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>`,
	}
	for _, needle := range required {
		if !strings.Contains(xmlStr, needle) {
			t.Fatalf("task XML missing %q:\n%s", needle, xmlStr)
		}
	}
}
