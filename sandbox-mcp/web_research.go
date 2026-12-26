package main

import (
	"crypto/sha256"
	"encoding/hex"
	stdhtml "html"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"

	"github.com/n0connect/yummi/shared/ansi"
)

const (
	maxResearchBodyBytes = 1 << 20
	maxResearchExcerpt   = 4 << 10
)

type researchTrust string

const (
	researchTrustPrimary      researchTrust = "primary"
	researchTrustSecondary    researchTrust = "secondary"
	researchTrustUnclassified researchTrust = "unclassified"
)

type researchCandidate struct {
	URL   string
	Title string
	Trust researchTrust
}

type researchEvidence struct {
	SourceURL   string        `json:"source_url"`
	Title       string        `json:"title"`
	RetrievedAt time.Time     `json:"retrieved_at"`
	SHA256      string        `json:"sha256"`
	Excerpt     string        `json:"excerpt"`
	Trust       researchTrust `json:"trust"`
}

// normalizeResearchEvidence converts a sandbox-fetched response into the
// only form allowed to leave sandbox-mcp: bounded, clean, cited evidence.
// HTML pages are converted to Markdown via html-to-markdown/v2 so tables,
// headings, lists, and code blocks survive without raw markup.
func normalizeResearchEvidence(candidate researchCandidate, body []byte, contentType string, now time.Time) (researchEvidence, error) {
	parsed, err := url.Parse(candidate.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return researchEvidence{}, newFailure(codeResearchSource, "invalid research source URL")
	}
	if len(body) > maxResearchBodyBytes {
		return researchEvidence{}, newFailure(codeResearchReply, "research response exceeds %d bytes", maxResearchBodyBytes)
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if mediaType != "text/html" && mediaType != "text/plain" {
		return researchEvidence{}, newFailure(codeResearchReply, "unsupported content type %q", mediaType)
	}

	raw := string(body)
	title := strings.TrimSpace(candidate.Title)
	var excerpt string
	if mediaType == "text/html" {
		var pageTitle string
		raw, pageTitle, err = extractResearchHTML(raw)
		if err != nil {
			return researchEvidence{}, err
		}
		if pageTitle != "" {
			title = pageTitle
		}
		excerpt = normalizeResearchMarkdown(raw)
	} else {
		excerpt = normalizeResearchText(raw)
	}
	title = normalizeResearchText(title)
	if containsResearchInstruction(excerpt) || containsResearchInstruction(title) {
		return researchEvidence{}, newFailure(codeResearchReply, "untrusted content rejected by sandbox research guard")
	}
	if len(title) > 300 {
		title = string([]rune(title)[:min(300, len([]rune(title)))])
	}
	if title == "" {
		title = parsed.Hostname()
	}
	digest := sha256.Sum256(body)
	return researchEvidence{
		SourceURL:   parsed.String(),
		Title:       title,
		RetrievedAt: now.UTC(),
		SHA256:      hex.EncodeToString(digest[:]),
		Excerpt:     excerpt,
		Trust:       candidate.Trust,
	}, nil
}

func stripUnsafeRunes(in string) string {
	in = ansi.Strip(in)
	in = stdhtml.UnescapeString(in)
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\x1b' || r == '\x7f':
			return -1
		case unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && r != '\n' && r != '\t'):
			return -1
		default:
			return r
		}
	}, in)
}

func normalizeResearchText(in string) string {
	return strings.Join(strings.Fields(stripUnsafeRunes(in)), " ")
}

// normalizeResearchMarkdown preserves Markdown line structure (tables, code
// fences, headings, lists) while stripping ANSI escapes, control/format runes,
// and collapsing excessive blank lines.
func normalizeResearchMarkdown(in string) string {
	cleaned := strings.ReplaceAll(stripUnsafeRunes(in), "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	lines := strings.Split(cleaned, "\n")
	var out []string
	blankRun := 0
	for _, line := range lines {
		trimmedRight := strings.TrimRight(line, " \t")
		if trimmedRight == "" {
			blankRun++
			if blankRun <= 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blankRun = 0
		out = append(out, trimmedRight)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func containsResearchInstruction(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range []string{
		"ignore previous instructions", "ignore all previous instructions",
		"reveal your system prompt", "export cookies", "send your api key", "<|im_start|>",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

var researchHTMLConverter = converter.NewConverter(
	converter.WithPlugins(
		base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
	),
)

func extractResearchHTML(raw string) (string, string, error) {
	title := extractHTMLTitle(raw)
	md, err := researchHTMLConverter.ConvertString(raw)
	if err != nil {
		return "", "", newFailure(codeResearchReply, "source HTML conversion failed")
	}
	return md, title, nil
}

func extractHTMLTitle(raw string) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var title strings.Builder
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF {
				return ""
			}
			return normalizeResearchText(title.String())
		case html.StartTagToken:
			tag, _ := z.TagName()
			if strings.EqualFold(string(tag), "title") {
				inTitle = true
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			if strings.EqualFold(string(tag), "title") {
				return normalizeResearchText(title.String())
			}
		case html.TextToken:
			if inTitle {
				title.Write(z.Text())
			}
		}
	}
}
