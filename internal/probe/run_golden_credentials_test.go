package probe_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestRunGoldenSavesNoCredential(t *testing.T) {
	withGoldenRun(t, func(t *testing.T, g *goldenRun) {
		forms := map[string]string{}
		for _, credential := range []string{goldenOCRCredential, goldenLLMCredential} {
			unescaped := &bytes.Buffer{}
			encoder := json.NewEncoder(unescaped)
			encoder.SetEscapeHTML(false)
			if err := encoder.Encode(credential); err != nil {
				t.Fatal(err)
			}
			for form, value := range map[string]string{
				"plain": credential, "query-encoded": url.QueryEscape(credential), "path-encoded": url.PathEscape(credential),
				"base64": base64.RawStdEncoding.EncodeToString([]byte(credential)), "base64url": base64.RawURLEncoding.EncodeToString([]byte(credential)),
				"JSON-escaped": strings.Trim(marshal(t, credential), `"`), "JSON-escaped, HTML kept": strings.Trim(strings.TrimSpace(unescaped.String()), `"`),
			} {
				forms[form+" of "+credential] = value
			}
		}
		// Every column of every row, named by the database, so a later column is read too.
		found := func(q interface {
			Query(context.Context, string, ...any) (pgx.Rows, error)
		}) []string {
			t.Helper()
			rows, _ := q.Query(t.Context(), `SELECT to_jsonb(r)::text FROM runs r UNION ALL SELECT to_jsonb(d)::text FROM run_documents d`) // CollectRows returns its error.
			saved, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil || len(saved) != 1+len(g.documents) {
				t.Fatalf("read %d rows: %v", len(saved), err)
			}
			var texts []string
			for _, row := range saved {
				texts = append(texts, row)
				// Decoded too, so JSON escapes and bytea's hex cannot hide a value.
				for dec := json.NewDecoder(strings.NewReader(row)); ; {
					token, err := dec.Token()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					if text, ok := token.(string); ok {
						if raw, err := hex.DecodeString(strings.TrimPrefix(text, `\x`)); err == nil && strings.HasPrefix(text, `\x`) {
							text = string(raw)
						}
						texts = append(texts, text)
					}
				}
			}
			var got []string
			for form, value := range forms {
				if slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(strings.ToLower(text), strings.ToLower(value)) }) {
					got = append(got, form)
				}
			}
			return got
		}
		if got := found(g.pool); len(got) != 0 {
			t.Fatalf("saved: %q", got)
		}
		// The scan finds what is planted: in text, in jsonb and in a bytea column added later.
		if _, err := g.pool.Exec(t.Context(), `ALTER TABLE run_documents ADD COLUMN added_later bytea`); err != nil {
			t.Fatal(err)
		}
		for _, plant := range []string{
			`UPDATE runs SET workflow_name=$1`,
			`UPDATE runs SET definitions=jsonb_set(definitions, '{planted}', to_jsonb($1::text))`,
			`UPDATE run_documents SET added_later=convert_to($1, 'UTF8')`,
		} {
			for form, value := range forms {
				tx, err := g.pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(t.Context(), plant, value); err != nil {
					t.Fatal(err)
				}
				if got := found(tx); !slices.Contains(got, form) {
					t.Errorf("%s: planted %s, found %q", plant, form, got)
				}
				if err := tx.Rollback(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
}
