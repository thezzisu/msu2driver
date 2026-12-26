// Package msu2driver embeds default bitmap fonts, layout templates, and agent skills.
package msu2driver

import "embed"

// EmbeddedFont holds the compressed 10px pan-CJK bitmap font (Fusion Pixel 10px zh_hans + UI icons).
//
//go:embed assets/fonts/fp10_zh_hans.m2bf.gz
var EmbeddedFont []byte

// EmbeddedTemplates holds the built-in declarative YAML layout templates.
//
//go:embed templates
var EmbeddedTemplates embed.FS

// EmbeddedSkills holds bundled AI agent skill directories.
//
//go:embed skills
var EmbeddedSkills embed.FS
