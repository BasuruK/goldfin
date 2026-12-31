package migrations_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/db/migrations"
	"github.com/BasuruK/goldfin/internal/testdb"
)

const plainConnectorsVersion = 20261022000000

const azureDocumentIntelligenceConnectorsVersion = 20261024120000

const llmConnectorsVersion = 20261101120000

const azureFoundryConnectorsVersion = 20261123120000

const runsVersion = 20261225120000

func migrateTo(t *testing.T, db *sql.DB, version int64) {
	t.Helper()
	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(t.Context(), version); err != nil {
		t.Fatal(err)
	}
}

func seedWebRequestConnector(t *testing.T, db *sql.DB) (id string, ciphertext []byte, label string, setAt time.Time) {
	t.Helper()
	label = "Prod key"
	setAt = time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	ciphertext = []byte{0x01, 0x02, 0x03}
	err := db.QueryRowContext(t.Context(), `
		INSERT INTO connectors (name, provider_type, base_url, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Fixture', 'web_request', 'https://example.com', $1, $2, $3)
		RETURNING id`, label, ciphertext, setAt).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, ciphertext, label, setAt
}

func TestAzureDocumentIntelligenceConnectorSchemaRoundTripAndRollback(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()

	migrateTo(t, db, plainConnectorsVersion)
	webID, webCipher, webLabel, webSetAt := seedWebRequestConnector(t, db)

	migrateTo(t, db, azureDocumentIntelligenceConnectorsVersion)

	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}

	var ocrID string
	const apiVersion = "2024-11-30"
	ocrCipher := []byte{0xaa, 0xbb}
	ocrSetAt := time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC)
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, api_version, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Azure OCR', 'azure_document_intelligence', 'https://ocr.example.cognitiveservices.azure.com', $1, 'Azure key', $2, $3)
		RETURNING id`, apiVersion, ocrCipher, ocrSetAt).Scan(&ocrID)
	if err != nil {
		t.Fatal(err)
	}

	var gotVersion string
	if err := db.QueryRowContext(ctx, `SELECT api_version FROM connectors WHERE id = $1`, ocrID).Scan(&gotVersion); err != nil {
		t.Fatal(err)
	}
	if gotVersion != apiVersion {
		t.Fatalf("api_version: got %q want %q", gotVersion, apiVersion)
	}

	var webAPIVersion sql.NullString
	if err := db.QueryRowContext(ctx, `
		SELECT api_version FROM connectors WHERE id = $1`, webID).Scan(&webAPIVersion); err != nil {
		t.Fatal(err)
	}
	if webAPIVersion.Valid {
		t.Fatalf("web_request connector must not have api_version, got %q", webAPIVersion.String)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, api_version)
		VALUES ('Mismatch', 'web_request', 'https://example.com', '2024-11-30')`)
	if err == nil {
		t.Fatal("expected web_request with api_version to be rejected")
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url)
		VALUES ('Missing version', 'azure_document_intelligence', 'https://ocr.example.cognitiveservices.azure.com')`)
	if err == nil {
		t.Fatal("expected azure_document_intelligence without api_version to be rejected")
	}

	migrateTo(t, db, llmConnectorsVersion)

	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}

	var afterName, afterProvider string
	var afterCipher []byte
	var afterLabel sql.NullString
	var afterSetAt sql.NullTime
	var afterAPI sql.NullString
	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, credential_label, credential_set_at, api_version
		FROM connectors WHERE id = $1`, webID).Scan(&afterName, &afterProvider, &afterCipher, &afterLabel, &afterSetAt, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterName != "Fixture" || afterProvider != "web_request" || string(afterCipher) != string(webCipher) ||
		!afterLabel.Valid || afterLabel.String != webLabel || !afterSetAt.Valid || !afterSetAt.Time.Equal(webSetAt) ||
		afterAPI.Valid {
		t.Fatalf("web_request row changed after rollback: %+v", afterName)
	}

	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, api_version
		FROM connectors WHERE id = $1`, ocrID).Scan(&afterName, &afterProvider, &afterCipher, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterProvider != "azure_document_intelligence" || !afterAPI.Valid || afterAPI.String != apiVersion ||
		string(afterCipher) != string(ocrCipher) {
		t.Fatalf("OCR configuration was lost on LLM rollback: provider=%s api=%v cipher=%x", afterProvider, afterAPI, afterCipher)
	}

	var secondOCRID string
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, api_version, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Azure OCR 2', 'azure_document_intelligence', 'https://ocr.example.cognitiveservices.azure.com', $1, 'Azure key', $2, $3)
		RETURNING id`, apiVersion, ocrCipher, ocrSetAt).Scan(&secondOCRID)
	if err != nil {
		t.Fatal("expected OCR insert to succeed after LLM rollback only")
	}

	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}

	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, credential_label, credential_set_at, api_version
		FROM connectors WHERE id = $1`, webID).Scan(&afterName, &afterProvider, &afterCipher, &afterLabel, &afterSetAt, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterName != "Fixture" || afterProvider != "web_request" || string(afterCipher) != string(webCipher) ||
		!afterLabel.Valid || afterLabel.String != webLabel || !afterSetAt.Valid || !afterSetAt.Time.Equal(webSetAt) ||
		afterAPI.Valid {
		t.Fatalf("web_request row changed after azure rollback: %+v", afterName)
	}

	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, api_version
		FROM connectors WHERE id = $1`, ocrID).Scan(&afterName, &afterProvider, &afterCipher, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterProvider != "azure_document_intelligence" || !afterAPI.Valid || afterAPI.String != apiVersion ||
		string(afterCipher) != string(ocrCipher) {
		t.Fatalf("OCR configuration was lost on azure rollback: provider=%s api=%v cipher=%x", afterProvider, afterAPI, afterCipher)
	}

	var rejectedID string
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, api_version)
		VALUES ('Bad OCR', 'azure_document_intelligence', 'https://ocr.example.cognitiveservices.azure.com', '2024-11-30')
		RETURNING id`).Scan(&rejectedID)
	if err == nil {
		t.Fatal("expected OCR insert to fail after azure rollback until migration is reapplied")
	}
}

func TestLLMConnectorSchemaRoundTripAndRollback(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()

	migrateTo(t, db, plainConnectorsVersion)
	webID, webCipher, webLabel, webSetAt := seedWebRequestConnector(t, db)

	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Up(ctx); err != nil {
		t.Fatal(err)
	}

	var llmID string
	llmCipher := []byte{0xcc, 0xdd}
	llmSetAt := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, llm_api_mode, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('OpenAI', 'openai', 'https://api.openai.com/v1', 'responses', 'Prod key', $1, $2)
		RETURNING id`, llmCipher, llmSetAt).Scan(&llmID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO connector_models (connector_id, model_id, enabled, source)
		VALUES ($1, 'gpt-4o-mini', true, 'manual'), ($1, 'gpt-4o', false, 'manual')`, llmID); err != nil {
		t.Fatal(err)
	}

	var mode string
	if err := db.QueryRowContext(ctx, `SELECT llm_api_mode FROM connectors WHERE id = $1`, llmID).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "responses" {
		t.Fatalf("llm_api_mode: got %q want responses", mode)
	}

	var enabledCount int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM connector_models WHERE connector_id = $1 AND enabled`, llmID).Scan(&enabledCount); err != nil {
		t.Fatal(err)
	}
	if enabledCount != 1 {
		t.Fatalf("enabled models: got %d want 1", enabledCount)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, llm_api_mode)
		VALUES ('Bad mix', 'web_request', 'https://example.com', 'responses')`)
	if err == nil {
		t.Fatal("expected web_request with llm_api_mode to be rejected")
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO connector_models (connector_id, model_id, enabled, source)
		VALUES ($1, 'gpt-4o-mini', true, 'manual')`, llmID)
	if err == nil {
		t.Fatal("expected duplicate model_id to be rejected")
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM connectors WHERE id = $1`, llmID); err != nil {
		t.Fatal(err)
	}

	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}

	var afterName, afterProvider string
	var afterCipher []byte
	var afterLabel sql.NullString
	var afterSetAt sql.NullTime
	var afterAPI sql.NullString
	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, credential_label, credential_set_at, api_version
		FROM connectors WHERE id = $1`, webID).Scan(&afterName, &afterProvider, &afterCipher, &afterLabel, &afterSetAt, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterName != "Fixture" || afterProvider != "web_request" || string(afterCipher) != string(webCipher) ||
		!afterLabel.Valid || afterLabel.String != webLabel || !afterSetAt.Valid || !afterSetAt.Time.Equal(webSetAt) ||
		afterAPI.Valid {
		t.Fatalf("web_request row changed after rollback: %+v", afterName)
	}
}

func TestAzureFoundryConnectorSchemaRoundTripAndRollback(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()

	migrateTo(t, db, plainConnectorsVersion)
	webID, webCipher, webLabel, webSetAt := seedWebRequestConnector(t, db)

	migrateTo(t, db, azureFoundryConnectorsVersion)

	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}

	var foundryID string
	foundryCipher := []byte{0xee, 0xff}
	foundrySetAt := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Foundry', 'azure_foundry', 'https://resource.services.ai.azure.com', 'Foundry key', $1, $2)
		RETURNING id`, foundryCipher, foundrySetAt).Scan(&foundryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO connector_models (connector_id, model_id, enabled, source)
		VALUES ($1, 'mistral-document-ai-2505', true, 'manual'), ($1, 'gpt-4o', false, 'manual')`, foundryID); err != nil {
		t.Fatal(err)
	}

	var apiVersion, llmMode sql.NullString
	if err := db.QueryRowContext(ctx, `
		SELECT api_version, llm_api_mode FROM connectors WHERE id = $1`, foundryID).Scan(&apiVersion, &llmMode); err != nil {
		t.Fatal(err)
	}
	if apiVersion.Valid || llmMode.Valid {
		t.Fatalf("azure_foundry must have null api_version and llm_api_mode, got api=%v llm=%v", apiVersion, llmMode)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, llm_api_mode, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Bad mode', 'azure_foundry', 'https://resource.services.ai.azure.com', 'responses', 'key', $1, $2)`,
		foundryCipher, foundrySetAt)
	if err == nil {
		t.Fatal("expected azure_foundry with llm_api_mode to be rejected")
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, api_version, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Bad version', 'azure_foundry', 'https://resource.services.ai.azure.com', '2024-11-30', 'key', $1, $2)`,
		foundryCipher, foundrySetAt)
	if err == nil {
		t.Fatal("expected azure_foundry with api_version to be rejected")
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM connectors WHERE id = $1`, foundryID); err != nil {
		t.Fatal(err)
	}

	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}

	var afterName, afterProvider string
	var afterCipher []byte
	var afterLabel sql.NullString
	var afterSetAt sql.NullTime
	var afterAPI sql.NullString
	err = db.QueryRowContext(ctx, `
		SELECT name, provider_type, credential_ciphertext, credential_label, credential_set_at, api_version
		FROM connectors WHERE id = $1`, webID).Scan(&afterName, &afterProvider, &afterCipher, &afterLabel, &afterSetAt, &afterAPI)
	if err != nil {
		t.Fatal(err)
	}
	if afterName != "Fixture" || afterProvider != "web_request" || string(afterCipher) != string(webCipher) ||
		!afterLabel.Valid || afterLabel.String != webLabel || !afterSetAt.Valid || !afterSetAt.Time.Equal(webSetAt) ||
		afterAPI.Valid {
		t.Fatalf("web_request row changed after foundry rollback: %+v", afterName)
	}

	var rejectedID string
	err = db.QueryRowContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Foundry', 'azure_foundry', 'https://resource.services.ai.azure.com', 'key', $1, $2)
		RETURNING id`, foundryCipher, foundrySetAt).Scan(&rejectedID)
	if err == nil {
		t.Fatal("expected azure_foundry insert to fail after rollback until migration is reapplied")
	}
}

func TestFoundryLLMMigrationRefusesRollbackWhileLLMConnectorsExist(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, 20261126120000)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Foundry OCR', 'azure_foundry', 'https://foundry.example.test', 'Fixture', $1, now())`, []byte{1}); err != nil {
		t.Fatal(err)
	}

	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(ctx, 20261209120000); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO connectors (name, provider_type, base_url, llm_api_mode, credential_label, credential_ciphertext, credential_set_at)
		VALUES ('Foundry LLM', 'azure_foundry', 'https://foundry.example.test/openai/v1', 'chat_completions', 'Fixture', $1, now())`, []byte{2}); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Down(ctx); err == nil {
		t.Fatal("rollback accepted with a Foundry LLM Connector")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM connectors WHERE name = 'Foundry LLM'`); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var mode sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT llm_api_mode FROM connectors WHERE name = 'Foundry OCR'`).Scan(&mode); err != nil || mode.Valid {
		t.Fatalf("existing Foundry OCR: mode %v, error %v", mode, err)
	}
}

func TestWorkflowColorMigrationPreservesExistingWorkflow(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, 20261209120000)

	const name = "Invoices"
	const nodes = `[{"id":"ocr","name":"Read invoice","connectorId":"fixture","inputNodeIds":[],"position":{"x":40,"y":120}}]`
	createdAt := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	var id string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO workflows (name, nodes_json, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, $4)
		RETURNING id`, name, nodes, createdAt, updatedAt).Scan(&id); err != nil {
		t.Fatal(err)
	}

	migrateTo(t, db, 20261210120000)

	var gotName string
	var nodesMatch bool
	var gotCreatedAt, gotUpdatedAt time.Time
	var color sql.NullString
	if err := db.QueryRowContext(ctx, `
		SELECT name, nodes_json = $2::jsonb, created_at, updated_at, color
		FROM workflows WHERE id = $1`, id, nodes).Scan(&gotName, &nodesMatch, &gotCreatedAt, &gotUpdatedAt, &color); err != nil {
		t.Fatal(err)
	}
	if gotName != name || !nodesMatch || !gotCreatedAt.Equal(createdAt) || !gotUpdatedAt.Equal(updatedAt) {
		t.Fatalf("Workflow changed after upgrade: name %q, nodes match %t, created at %v, updated at %v",
			gotName, nodesMatch, gotCreatedAt, gotUpdatedAt)
	}
	if color.Valid {
		t.Fatalf("existing Workflow color = %q, want NULL", color.String)
	}
}

func TestSavedWorkflowsLinkExistingNodeGraphs(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, 20261213120000)
	if _, err := db.ExecContext(ctx, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'Invoices', '[]')`); err != nil {
		t.Fatal(err)
	}
	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(ctx, 20261215120000); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM saved_workflows").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected empty Workflow library, got %d: %v", count, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO saved_workflows (name, graph_id) VALUES ('Daily', 'g'), ('Monthly', 'g')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM workflows WHERE id = 'g'`); err == nil {
		t.Fatal("deleted a linked Node Graph")
	}
	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRowContext(ctx, "SELECT name FROM workflows WHERE id = 'g'").Scan(&name); err != nil || name != "Invoices" {
		t.Fatalf("rollback lost Node Graph: %q %v", name, err)
	}
}

func TestWorkflowProbesKeepOnePerSavedWorkflow(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, 20261215120000)
	if _, err := db.ExecContext(ctx, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'Invoices', '[]')`); err != nil {
		t.Fatal(err)
	}
	const saveWorkflow = `INSERT INTO saved_workflows (id, name, graph_id) VALUES ('daily', 'Daily', 'g')`
	if _, err := db.ExecContext(ctx, saveWorkflow); err != nil {
		t.Fatal(err)
	}
	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.UpTo(ctx, 20261222120000); err != nil {
		t.Fatal(err)
	}
	const saveProbe = `
		INSERT INTO workflow_probes (workflow_id, workflow_name, graph_nodes, results, document_name, document_size, duration_ms, finished_at)
		VALUES ('daily', 'Daily', '[]', '[]', 'invoice.pdf', 12345, 4200, now())`
	if _, err := db.ExecContext(ctx, saveProbe); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, saveProbe); err == nil {
		t.Fatal("saved a second Probe for one Workflow")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM saved_workflows WHERE id = 'daily'`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM workflow_probes").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected the Probe to go with its Workflow, got %d: %v", count, err)
	}

	if _, err := db.ExecContext(ctx, saveWorkflow); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, saveProbe); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM workflow_probes").Scan(&count); err == nil {
		t.Fatal("workflow_probes survived rollback")
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM saved_workflows").Scan(&count); err != nil || count != 1 {
		t.Fatalf("rollback lost the saved Workflow, got %d: %v", count, err)
	}
	if _, err := migrator.UpTo(ctx, 20261222120000); err != nil {
		t.Fatal(err)
	}
}

func TestDatasetSchemaRoundTripAndRollback(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, 20261224120000)
	if _, err := db.ExecContext(ctx, `INSERT INTO datasets (id, name) VALUES ('invoices', 'Invoices')`); err != nil {
		t.Fatal(err)
	}
	const addDocument = `
		INSERT INTO dataset_documents (dataset_id, name, media_type, size)
		VALUES ('invoices', 'invoice.pdf', 'application/pdf', 12345)`
	for range 2 {
		if _, err := db.ExecContext(ctx, addDocument); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM datasets WHERE id = 'invoices'`); err == nil {
		t.Fatal("removed a Dataset that still has Documents")
	}

	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var datasets, documents sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('datasets'), to_regclass('dataset_documents')").Scan(&datasets, &documents); err != nil {
		t.Fatal(err)
	}
	if datasets.Valid || documents.Valid {
		t.Fatalf("tables survived rollback: %q %q", datasets.String, documents.String)
	}
	migrateTo(t, db, 20261224120000)
}

func seedSavedWorkflow(t *testing.T, db *sql.DB) (savedID string) {
	t.Helper()
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'Invoices', '[]')`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		INSERT INTO saved_workflows (id, name, graph_id) VALUES ('daily', 'Daily', 'g')
		RETURNING id`).Scan(&savedID); err != nil {
		t.Fatal(err)
	}
	return savedID
}

func insertRun(t *testing.T, db *sql.DB, workflowID, state string, finishedAt *time.Time) (runID string) {
	t.Helper()
	ctx := t.Context()
	const definitions = `{"formatVersion":1,"graph":{"nodes":[]}}`
	var err error
	if finishedAt == nil {
		err = db.QueryRowContext(ctx, `
			INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
			VALUES ($1, 'Daily', 'Invoices', $2::jsonb, $3)
			RETURNING id`, workflowID, definitions, state).Scan(&runID)
	} else {
		err = db.QueryRowContext(ctx, `
			INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state, finished_at)
			VALUES ($1, 'Daily', 'Invoices', $2::jsonb, $3, $4)
			RETURNING id`, workflowID, definitions, state, *finishedAt).Scan(&runID)
	}
	if err != nil {
		t.Fatal(err)
	}
	return runID
}

func TestRunsStateConstraintsTableDriven(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	savedA := seedSavedWorkflow(t, db)
	if _, err := db.ExecContext(ctx, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g2', 'Receipts', '[]')`); err != nil {
		t.Fatal(err)
	}
	var savedB string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO saved_workflows (id, name, graph_id) VALUES ('monthly', 'Monthly', 'g2')
		RETURNING id`).Scan(&savedB); err != nil {
		t.Fatal(err)
	}
	finished := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	runDone := insertRun(t, db, savedA, "completed", &finished)
	for _, state := range []string{"cancelled", "interrupted"} {
		insertRun(t, db, savedA, state, &finished)
	}
	insertRun(t, db, savedA, "running", nil)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
		VALUES ($1, 'Daily', 'Invoices', '{"formatVersion":1}'::jsonb, 'bogus')`, savedA); err == nil {
		t.Fatal("unknown runs state accepted")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state, finished_at)
		VALUES ($1, 'Daily', 'Invoices', '{"formatVersion":1}'::jsonb, 'running', $2)`, savedA, finished); err == nil {
		t.Fatal("running Run with finished_at accepted")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
		VALUES ($1, 'Daily', 'Invoices', '{"formatVersion":1}'::jsonb, 'completed')`, savedA); err == nil {
		t.Fatal("completed Run without finished_at accepted")
	}
	for i, state := range []string{"pending", "running", "completed", "failed", "cancelled"} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
			VALUES ($1, $2, $3, 'invoice.pdf', 12345, $4)`,
			runDone, i, "doc-"+state, state); err != nil {
			t.Fatalf("run_documents state %q rejected: %v", state, err)
		}
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 99, 'doc-bogus', 'invoice.pdf', 12345, 'bogus')`, runDone); err == nil {
		t.Fatal("unknown run_documents state accepted")
	}
	var nullableFinished sql.NullTime
	if err := db.QueryRowContext(ctx, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 50, 'doc-null-times', 'invoice.pdf', 12345, 'cancelled')
		RETURNING finished_at`, runDone).Scan(&nullableFinished); err != nil || nullableFinished.Valid {
		t.Fatalf("cancelled Document may omit duration and finished_at: %v valid=%v", err, nullableFinished.Valid)
	}
	insertRun(t, db, savedB, "running", nil)
}

func TestRunsAllowOnlyOneInProgressPerWorkflow(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	savedID := seedSavedWorkflow(t, db)
	insertRun(t, db, savedID, "running", nil)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
		VALUES ($1, 'Daily', 'Invoices', '{"formatVersion":1}'::jsonb, 'running')`, savedID); err == nil {
		t.Fatal("two writers: second Run in progress on one Workflow was accepted")
	}
	finished := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	insertRun(t, db, savedID, "completed", &finished)
}

func TestDeletingWorkflowDeletesRuns(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	savedID := seedSavedWorkflow(t, db)
	runID := insertRun(t, db, savedID, "running", nil)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 0, 'doc-1', 'invoice.pdf', 12345, 'pending')`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM saved_workflows WHERE id = $1`, savedID); err != nil {
		t.Fatal(err)
	}
	var runs, docs sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('runs'), to_regclass('run_documents')`).Scan(&runs, &docs); err != nil {
		t.Fatal(err)
	}
	if runs.String == "" {
		t.Fatal("runs table missing")
	}
	var runCount, docCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE id = $1`, runID).Scan(&runCount); err != nil || runCount != 0 {
		t.Fatalf("Run survived Workflow delete: count=%d err=%v", runCount, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM run_documents WHERE run_id = $1`, runID).Scan(&docCount); err != nil || docCount != 0 {
		t.Fatalf("run_documents survived Workflow delete: count=%d err=%v", docCount, err)
	}
}

func TestDeletingDocumentOrDatasetLeavesRunRowsIntact(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	savedID := seedSavedWorkflow(t, db)
	finished := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	runID := insertRun(t, db, savedID, "completed", &finished)
	const addDoc = `
		INSERT INTO dataset_documents (dataset_id, name, media_type, size)
		VALUES ('invoices', 'invoice.pdf', 'application/pdf', 12345)
		RETURNING id`
	if _, err := db.ExecContext(ctx, `INSERT INTO datasets (id, name) VALUES ('invoices', 'Invoices')`); err != nil {
		t.Fatal(err)
	}
	var documentID string
	if err := db.QueryRowContext(ctx, addDoc).Scan(&documentID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 0, $2, 'invoice.pdf', 12345, 'completed')`, runID, documentID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM dataset_documents WHERE id = $1`, documentID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM datasets WHERE id = 'invoices'`); err != nil {
		t.Fatal(err)
	}
	var runCount, docCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE id = $1`, runID).Scan(&runCount); err != nil || runCount != 1 {
		t.Fatalf("Run rows changed after Dataset delete: count=%d err=%v", runCount, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM run_documents WHERE run_id = $1`, runID).Scan(&docCount); err != nil || docCount != 1 {
		t.Fatalf("run_documents changed after Document delete: count=%d err=%v", docCount, err)
	}
}

func TestRunsTablesHoldNoCredentialOrDocumentBytes(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	var forbidden int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name IN ('runs', 'run_documents')
		  AND (data_type = 'bytea'
		       OR column_name ILIKE '%credential%'
		       OR column_name ILIKE '%ciphertext%'
		       OR column_name ILIKE '%bytes%'
		       OR column_name = 'content'
		       OR column_name = 'payload')`).Scan(&forbidden); err != nil {
		t.Fatal(err)
	}
	if forbidden != 0 {
		t.Fatalf("found %d forbidden column(s) on runs or run_documents", forbidden)
	}
}

func TestRunsRollbackDropsAllRuns(t *testing.T) {
	_, db := testdb.New(t)
	ctx := t.Context()
	migrateTo(t, db, runsVersion)
	savedID := seedSavedWorkflow(t, db)
	runID := insertRun(t, db, savedID, "running", nil)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 0, 'doc-1', 'invoice.pdf', 12345, 'pending')`, runID); err != nil {
		t.Fatal(err)
	}
	migrator, err := migrations.NewSchemaProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var runs, docs sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('runs'), to_regclass('run_documents')`).Scan(&runs, &docs); err != nil {
		t.Fatal(err)
	}
	if runs.Valid || docs.Valid {
		t.Fatalf("rollback after data exists: tables survived: %q %q", runs.String, docs.String)
	}
	migrateTo(t, db, runsVersion)
}
