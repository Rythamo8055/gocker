// Package docs carries the description of the API into the program, for assistants that work with the panel.
package docs

import _ "embed"

// API describes every route.
//
//go:embed API.md
var API string

// Skill is one page for an assistant that works with Gocker.
//
//go:embed assistant/SKILL.md
var Skill string
