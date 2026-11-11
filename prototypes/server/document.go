package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"
)

type documentNode struct {
	Type    string                     `json:"type"`
	Text    *string                    `json:"text,omitempty"`
	Content []documentNode             `json:"content,omitempty"`
	Marks   []documentMark             `json:"marks,omitempty"`
	Attrs   map[string]json.RawMessage `json:"attrs,omitempty"`
}
type documentMark struct {
	Type  string                     `json:"type"`
	Attrs map[string]json.RawMessage `json:"attrs,omitempty"`
}

func validDocument(raw json.RawMessage) bool {
	var root documentNode
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&root) != nil || root.Type != "doc" {
		return false
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return false
	}
	count := 0
	return validNode(root, 0, &count)
}

func isBlock(kind string) bool {
	switch kind {
	case "paragraph", "heading", "blockquote", "bulletList", "orderedList", "codeBlock", "horizontalRule":
		return true
	default:
		return false
	}
}

func validNode(n documentNode, depth int, count *int) bool {
	*count++
	if depth > 32 || *count > 5000 {
		return false
	}
	if n.Type != "text" && n.Text != nil {
		return false
	}
	if len(n.Marks) > 0 && n.Type != "text" && n.Type != "hardBreak" {
		return false
	}
	seenMarks := make(map[string]bool, len(n.Marks))
	for _, mark := range n.Marks {
		if seenMarks[mark.Type] || (mark.Type == "code" && len(n.Marks) != 1) || !validMark(mark) {
			return false
		}
		seenMarks[mark.Type] = true
	}
	switch n.Type {
	case "text":
		return n.Text != nil && *n.Text != "" && len(n.Content) == 0
	case "hardBreak", "horizontalRule":
		return len(n.Content) == 0
	case "doc":
		if depth != 0 || len(n.Content) == 0 {
			return false
		}
	case "paragraph", "heading":
		if n.Type == "heading" {
			if raw, ok := n.Attrs["level"]; ok {
				var level int
				if json.Unmarshal(raw, &level) != nil || level < 1 || level > 6 {
					return false
				}
			}
		}
	case "blockquote", "bulletList", "orderedList", "listItem":
		if len(n.Content) == 0 {
			return false
		}
		if n.Type == "listItem" && n.Content[0].Type != "paragraph" {
			return false
		}
		if n.Type == "orderedList" {
			if raw, ok := n.Attrs["start"]; ok {
				var start int
				if json.Unmarshal(raw, &start) != nil {
					return false
				}
			}
		}
	case "codeBlock":
	default:
		return false
	}
	for _, child := range n.Content {
		switch n.Type {
		case "doc", "blockquote", "listItem":
			if !isBlock(child.Type) {
				return false
			}
		case "paragraph", "heading":
			if child.Type != "text" && child.Type != "hardBreak" {
				return false
			}
		case "bulletList", "orderedList":
			if child.Type != "listItem" {
				return false
			}
		case "codeBlock":
			if child.Type != "text" || len(child.Marks) > 0 {
				return false
			}
		}
		if !validNode(child, depth+1, count) {
			return false
		}
	}
	return true
}

func validMark(mark documentMark) bool {
	switch mark.Type {
	case "bold", "italic", "strike", "underline", "code":
		return true
	case "link":
		raw, ok := mark.Attrs["href"]
		if !ok || string(raw) == "null" {
			return true
		}
		var href string
		if json.Unmarshal(raw, &href) != nil || len(href) > 2048 {
			return false
		}
		parsed, err := url.Parse(strings.TrimSpace(href))
		if err != nil {
			return false
		}
		switch strings.ToLower(parsed.Scheme) {
		case "", "http", "https", "mailto", "tel":
			return true
		}
	}
	return false
}
