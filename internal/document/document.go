// Package document recognises the type of an uploaded Document from its declared header and its bytes.
package document

import (
	"archive/zip"
	"bytes"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/azureocr"
)

// DetectType returns the MIME type of a PDF, JPEG, PNG, DOCX or plain-text Document, or "" to refuse it.
// Empty data counts as plain text, so callers refuse an empty Document first.
func DetectType(header string, data []byte) string {
	switch detected := DetectOCRType(header, data); {
	case detected == azureocr.DOCXMIME && !isDOCX(data):
		return ""
	case detected == "" && isUTF8Text(header, data):
		return "text/plain"
	default:
		return detected
	}
}

// DetectOCRType returns the MIME type of a Document to send to OCR, or "" to refuse it.
// It takes any ZIP for a DOCX and leaves the provider to reject one that is not.
func DetectOCRType(header string, data []byte) string {
	declared, _, err := mime.ParseMediaType(strings.TrimSpace(header))
	if err != nil {
		declared = ""
	}
	declared = strings.ToLower(declared)
	sniffed := strings.ToLower(http.DetectContentType(data))
	if sniffed == "application/zip" {
		sniffed = azureocr.DOCXMIME // Sniffing cannot tell a DOCX from any other ZIP; Azure rejects a plain ZIP.
	}
	if azureocr.SupportedMIME(sniffed) && matchesMIME(sniffed, data) {
		if declared == "" || declared == "application/octet-stream" || declared == sniffed {
			return sniffed
		}
		return ""
	}
	if azureocr.SupportedMIME(declared) && matchesMIME(declared, data) {
		return declared
	}
	return ""
}

func matchesMIME(mimeType string, data []byte) bool {
	switch mimeType {
	case azureocr.PDFMIME:
		scan := data
		if len(scan) > 1024 {
			scan = scan[:1024]
		}
		return bytes.Contains(scan, []byte("%PDF-"))
	case azureocr.JPEGMIME:
		return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	case azureocr.PNGMIME:
		return bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
	case azureocr.DOCXMIME:
		return bytes.HasPrefix(data, []byte{'P', 'K', 3, 4})
	default:
		return false
	}
}

func isUTF8Text(header string, data []byte) bool {
	declared, _, _ := mime.ParseMediaType(header)
	sniffed := http.DetectContentType(data)
	if azureocr.SupportedMIME(declared) || !strings.HasPrefix(sniffed, "text/") || !utf8.Valid(data) {
		return false
	}
	return bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' && r != '\f'
	}) < 0
}

// Check the directory only, without expanding untrusted ZIP contents.
func isDOCX(data []byte) bool {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(reader.File, func(f *zip.File) bool { return f.Name == "word/document.xml" }) &&
		slices.ContainsFunc(reader.File, func(f *zip.File) bool { return f.Name == "[Content_Types].xml" })
}
