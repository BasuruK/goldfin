package document_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/document"
)

const (
	docx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	pdf  = "%PDF-1.4\n"
	jpeg = "\xFF\xD8\xFF\xE0\x00\x10"
	png  = "\x89PNG\r\n\x1a\n\x00\x00"
)

func TestDetectOCRType(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header string
		body   string
		want   string
	}{
		{"pdf_sniffed", "", pdf, "application/pdf"},
		{"jpeg_sniffed", "", jpeg, "image/jpeg"},
		{"png_sniffed", "", png, "image/png"},
		{"jpeg_declared", "image/jpeg", jpeg, "image/jpeg"},
		{"octet_stream_uses_sniffed", "application/octet-stream", png, "image/png"},
		{"header_case_and_parameters", " IMAGE/PNG; a=b ", png, "image/png"},
		{"malformed_header_is_ignored", ";;;", png, "image/png"},
		{"bad_parameter_discards_the_header", "application/pdf; =", jpeg, "image/jpeg"},
		{"plain_text_as_pdf", "application/pdf", "not a pdf", ""},
		{"jpeg_labelled_pdf", "application/pdf", jpeg, ""},
		{"pdf_labelled_docx", docx, pdf, ""},
		{"text_is_refused", "text/plain", "Invoice 42", ""},
		{"empty_is_refused", "", "", ""},
		{"gif_is_refused", "image/gif", "GIF89a", ""},

		{"pdf_beyond_sniff_window", "application/pdf", strings.Repeat(" ", 600) + pdf, "application/pdf"},
		{"pdf_beyond_sniff_window_undeclared", "", strings.Repeat(" ", 600) + pdf, ""},
		{"pdf_marker_ends_at_1024", "application/pdf", strings.Repeat(" ", 1019) + "%PDF-x", "application/pdf"},
		{"pdf_marker_crosses_1024", "application/pdf", strings.Repeat(" ", 1020) + "%PDF-", ""},

		{"jpeg_magic_only", "image/jpeg", "\xFF\xD8\xFF", "image/jpeg"},
		{"jpeg_truncated", "image/jpeg", "\xFF\xD8", ""},
		{"jpeg_wrong_byte_0", "image/jpeg", "\x00\xD8\xFF", ""},
		{"jpeg_wrong_byte_1", "image/jpeg", "\xFF\x00\xFF", ""},
		{"jpeg_wrong_byte_2", "image/jpeg", "\xFF\xD8\x00", ""},
		{"png_magic_only", "image/png", "\x89PNG\r\n\x1a\n", "image/png"},
		{"png_truncated", "image/png", "\x89PNG\r\n\x1a", ""},

		// The OCR Probe does not look inside a ZIP; the provider refuses one that is not a DOCX.
		{"zip_magic_is_docx", "", "PK\x03\x04", docx},
		{"zip_declared_docx", docx, "PK\x03\x04", docx},
		{"zip_declared_octet_stream", "application/octet-stream", "PK\x03\x04", docx},
		{"zip_declared_zip", "application/zip", "PK\x03\x04", ""},
		{"docx_truncated", docx, "PK\x03", ""},
		{"docx_wrong_byte_0", docx, "xK\x03\x04", ""},
		{"docx_wrong_byte_1", docx, "Px\x03\x04", ""},
		{"docx_wrong_byte_2", docx, "PKx\x04", ""},
		{"docx_wrong_byte_3", docx, "PK\x03x", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := document.DetectOCRType(tc.header, []byte(tc.body)); got != tc.want {
				t.Fatalf("DetectOCRType: got %q want %q", got, tc.want)
			}
		})
	}
}

func TestDetectType(t *testing.T) {
	docxBody := zipWith(t, "[Content_Types].xml", "word/document.xml")

	for _, tc := range []struct {
		name   string
		header string
		body   string
		want   string
	}{
		{"pdf", "application/pdf", pdf, "application/pdf"},
		{"jpeg", "image/jpeg", jpeg, "image/jpeg"},
		{"png", "image/png", png, "image/png"},
		{"jpeg_labelled_pdf", "application/pdf", jpeg, ""},

		{"docx_sniffed", "", docxBody, docx},
		{"docx_declared", docx, docxBody, docx},
		{"zip_without_word_document", docx, zipWith(t, "[Content_Types].xml"), ""},
		{"zip_without_content_types", docx, zipWith(t, "word/document.xml"), ""},
		{"broken_zip", docx, "PK\x03\x04", ""},

		{"text", "text/plain", "Invoice 42", "text/plain"},
		{"text_undeclared", "", "Invoice 42", "text/plain"},
		{"text_whitespace_controls", "text/plain", "a\nb\tc\rd\fe", "text/plain"},
		{"text_declared_as_other_type", "image/gif", "Invoice 42", "text/plain"},
		{"text_with_malformed_header", ";;;", "Invoice 42", "text/plain"},
		{"html_is_text", "text/html", "<html></html>", "text/plain"},
		{"xml_is_text", "application/xml", "<?xml version=\"1.0\"?>", "text/plain"},
		{"non_ascii_text", "", "café", "text/plain"},
		// Callers refuse an empty file before detecting its type.
		{"empty_is_text", "", "", "text/plain"},
		{"pdf_beyond_sniff_window_undeclared", "", strings.Repeat(" ", 600) + pdf, "text/plain"},

		{"text_as_pdf", "application/pdf", "Invoice 42", ""},
		// Unlike DetectOCRType, the text rule still reads the type of a header with a bad parameter.
		{"text_as_pdf_with_bad_parameter", "application/pdf; =", "Invoice 42", ""},
		{"text_as_jpeg", "IMAGE/JPEG", "Invoice 42", ""},
		{"text_as_png", "image/png", "Invoice 42", ""},
		{"text_as_docx", docx, "Invoice 42", ""},
		{"invalid_utf8", "text/plain", "caf\xe9", ""},
		{"nul_byte", "text/plain", "a\x00b", ""},
		{"escape_character", "text/plain", "a\x1bb", ""},
		{"delete_character", "text/plain", "a\x7fb", ""},
		{"leading_control_character", "text/plain", "\x1bab", ""},
		{"gif", "text/plain", "GIF89a", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := document.DetectType(tc.header, []byte(tc.body)); got != tc.want {
				t.Fatalf("DetectType: got %q want %q", got, tc.want)
			}
		})
	}
}

func zipWith(t *testing.T, names ...string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
