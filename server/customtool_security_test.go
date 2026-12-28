package server

import "testing"

func TestCustomToolNamesCannotShadowSystemTools(t *testing.T) {
	for _, name := range []string{
		"Bash", "Read", "Write", "TaskStop", "AskUserQuestion", "taskstop", "read",
		"Skill", "add_task_scope", "add_company_scope", "mcp__server__tool",
	} {
		if !isReservedCustomToolKey(name) {
			t.Errorf("system tool name %q was not reserved", name)
		}
	}
	if isReservedCustomToolKey("definitech_custom_lookup") {
		t.Fatal("ordinary custom tool name was incorrectly reserved")
	}
}
