package docparser

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/Tencent/WeKnora/internal/types"
)

// xmindTopic mirrors the topic tree XMind writes to content.json and to the
// legacy content.xml sheet structure.
type xmindNoteText struct {
	Content string `json:"content"`
}

type xmindNotes struct {
	Plain *xmindNoteText `json:"plain"`
	HTML  *xmindNoteText `json:"html"`
}

type xmindChildren struct {
	Attached []*xmindTopic `json:"attached"`
	Detached []*xmindTopic `json:"detached"`
}

type xmindTopic struct {
	Title    string        `json:"title"`
	Notes    *xmindNotes   `json:"notes"`
	Labels   []string      `json:"labels"`
	Children xmindChildren `json:"children"`
}

type xmindSheet struct {
	Title     string      `json:"title"`
	RootTopic *xmindTopic `json:"rootTopic"`
}

// xmindSheetsFromJSON accepts the shapes found in the wild: an array of
// sheets, an object wrapping a sheets array, and a single root topic object.
func xmindSheetsFromJSON(data []byte) ([]xmindSheet, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	switch trimmed[0] {
	case '[':
		var sheets []xmindSheet
		if err := json.Unmarshal(trimmed, &sheets); err != nil {
			return nil, err
		}
		return sheets, nil
	case '{':
		var probe struct {
			Sheets    []xmindSheet  `json:"sheets"`
			RootTopic *xmindTopic   `json:"rootTopic"`
			Title     string        `json:"title"`
			Notes     *xmindNotes   `json:"notes"`
			Labels    []string      `json:"labels"`
			Children  xmindChildren `json:"children"`
		}
		if err := json.Unmarshal(trimmed, &probe); err != nil {
			return nil, err
		}
		if len(probe.Sheets) > 0 {
			return probe.Sheets, nil
		}
		if probe.RootTopic != nil {
			return []xmindSheet{{Title: probe.Title, RootTopic: probe.RootTopic}}, nil
		}
		topic := &xmindTopic{
			Title:    probe.Title,
			Notes:    probe.Notes,
			Labels:   probe.Labels,
			Children: probe.Children,
		}
		return []xmindSheet{{Title: probe.Title, RootTopic: topic}}, nil
	default:
		return nil, fmt.Errorf("unexpected XMind content.json prefix %q", trimmed[0])
	}
}

// parseXMindLegacyXML walks content.xml topic elements in document order.
// Every topic element owns the nearest enclosing topic as its parent.
func parseXMindLegacyXML(data []byte) ([]*xmindTopic, error) {
	decoder := builtinXMLDecoder(bytes.NewReader(data))
	var stack []*xmindTopic
	var roots []*xmindTopic
	var inTitle, inNotes bool
	var notesText strings.Builder
	var notesOwner *xmindTopic
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch typed := token.(type) {
		case xml.StartElement:
			switch typed.Name.Local {
			case "topic":
				node := &xmindTopic{}
				if len(stack) > 0 {
					parent := stack[len(stack)-1]
					parent.Children.Attached = append(parent.Children.Attached, node)
				} else {
					roots = append(roots, node)
				}
				stack = append(stack, node)
			case "title":
				inTitle = len(stack) > 0
			case "notes":
				if len(stack) > 0 {
					inNotes = true
					notesOwner = stack[len(stack)-1]
					notesText.Reset()
				}
			}
		case xml.CharData:
			if inTitle && len(stack) > 0 {
				stack[len(stack)-1].Title += string(typed)
			}
			if inNotes {
				notesText.WriteString(string(typed))
			}
		case xml.EndElement:
			switch typed.Name.Local {
			case "topic":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "title":
				inTitle = false
			case "notes":
				inNotes = false
				if notesOwner != nil {
					if note := strings.TrimSpace(notesText.String()); note != "" {
						notesOwner.Notes = &xmindNotes{Plain: &xmindNoteText{Content: note}}
					}
				}
				notesOwner = nil
			}
		}
	}
	return roots, nil
}

func xmindTitle(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func xmindLabelsSuffix(labels []string) string {
	cleaned := make([]string, 0, len(labels))
	for _, label := range labels {
		if label = strings.TrimSpace(label); label != "" {
			cleaned = append(cleaned, markdownImageAltReplacer.Replace(label))
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return " *[" + strings.Join(cleaned, ", ") + "]*"
}

func xmindNoteContent(notes *xmindNotes) string {
	if notes == nil {
		return ""
	}
	if notes.Plain != nil && strings.TrimSpace(notes.Plain.Content) != "" {
		return strings.TrimSpace(notes.Plain.Content)
	}
	if notes.HTML != nil && strings.TrimSpace(notes.HTML.Content) != "" {
		if doc, err := goquery.NewDocumentFromReader(strings.NewReader(notes.HTML.Content)); err == nil {
			return strings.TrimSpace(doc.Text())
		}
		return strings.TrimSpace(notes.HTML.Content)
	}
	return ""
}

func writeXMindNotes(out *builtinTextBuffer, notes *xmindNotes) {
	content := xmindNoteContent(notes)
	if content == "" {
		return
	}
	wrote := false
	for _, line := range strings.Split(content, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		out.WriteString("> " + line + "\n")
		wrote = true
	}
	if wrote {
		out.WriteString("\n")
	}
}

func writeXMindTopic(out *builtinTextBuffer, topic *xmindTopic, depth int) {
	if topic == nil || out.Truncated() {
		return
	}
	title := xmindTitle(topic.Title)
	suffix := xmindLabelsSuffix(topic.Labels)
	if title == "" && len(topic.Children.Attached) == 0 && xmindNoteContent(topic.Notes) == "" {
		return
	}
	if title == "" {
		title = "Topic"
	}
	if depth <= 2 {
		out.WriteString(strings.Repeat("#", depth+1) + " " + title + suffix + "\n\n")
	} else {
		out.WriteString(strings.Repeat("  ", depth-3) + "- " + title + suffix + "\n")
	}
	writeXMindNotes(out, topic.Notes)
	for _, child := range topic.Children.Attached {
		writeXMindTopic(out, child, depth+1)
	}
	for _, child := range topic.Children.Detached {
		out.WriteString("\n")
		writeXMindTopic(out, child, depth+1)
	}
}

func writeXMindRoot(out *builtinTextBuffer, root *xmindTopic, sheetTitle string) {
	if root == nil {
		if sheetTitle != "" {
			out.WriteString("# " + sheetTitle + "\n\n")
		}
		return
	}
	title := xmindTitle(root.Title)
	if title == "" {
		title = xmindTitle(sheetTitle)
	}
	if title == "" {
		title = "Topic"
	}
	out.WriteString("# " + title + xmindLabelsSuffix(root.Labels) + "\n\n")
	writeXMindNotes(out, root.Notes)
	for _, child := range root.Children.Attached {
		writeXMindTopic(out, child, 1)
	}
	for _, child := range root.Children.Detached {
		out.WriteString("\n")
		writeXMindTopic(out, child, 1)
	}
}

// xmindToResult prefers the modern content.json and falls back to the legacy
// content.xml tree. Both are inside the zip and bounded by the shared budget.
func xmindToResult(ctx context.Context, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	archive, err := openBuiltinArchive(data)
	if err != nil {
		return nil, fmt.Errorf("xmind: %w", err)
	}
	buf := newBuiltinTextBuffer(builtinMaxMarkdownBytes, builtinTruncationMarker)
	format := ""
	var jsonReadErr error
	if content, readErr := archive.readByName("content.json"); readErr == nil {
		sheets, jsonErr := xmindSheetsFromJSON(content)
		if jsonErr == nil && len(sheets) > 0 {
			format = "content.json"
			for _, sheet := range sheets {
				writeXMindRoot(buf, sheet.RootTopic, sheet.Title)
				if buf.Truncated() {
					break
				}
			}
		}
	} else {
		jsonReadErr = readErr
	}
	if format == "" {
		content, readErr := archive.readByName("content.xml")
		if readErr != nil {
			// A missing content.json is normal; an archive that blew the
			// budget must be reported, not retried against the other entry.
			if jsonReadErr != nil && errors.Is(jsonReadErr, errBuiltinArchiveBudget) {
				return nil, fmt.Errorf("xmind: %w", jsonReadErr)
			}
			return nil, fmt.Errorf("xmind: no content.json or content.xml: %w", readErr)
		}
		roots, xmlErr := parseXMindLegacyXML(content)
		if xmlErr != nil {
			return nil, fmt.Errorf("xmind content.xml: %w", xmlErr)
		}
		if len(roots) == 0 {
			return nil, errors.New("xmind: no topics found")
		}
		format = "content.xml"
		for _, root := range roots {
			writeXMindRoot(buf, root, "")
			if buf.Truncated() {
				break
			}
		}
	}
	markdown := strings.TrimSpace(buf.String())
	if markdown == "" {
		return nil, errors.New("xmind: no topics found")
	}
	return &types.ReadResult{
		MarkdownContent: markdown,
		Metadata:        map[string]string{"format": format},
	}, nil
}
