package main

import "testing"

// browse writes its own MCP entry (`browse install`); the catalog writer must
// not write a second one.
func TestBrowseWiredByYwai(t *testing.T) {
	if !wiredByYwai["browse"] {
		t.Fatal("browse must be skipped by the generic catalog writer")
	}
}
