package probe

import (
	"context"
	"errors"
	"strings"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type nodeResolution struct {
	kind string
	ocr  *ocrResolved
	llm  *llmNodeResolved
	err  error
}

type llmNodeResolved struct {
	cfg           llm.Config
	promptVersion *promptVersionResponse
}

func (h *workflowHandler) resolveWorkflow(ctx context.Context, nodes []workflow.Node) (map[string]nodeResolution, error) {
	out := make(map[string]nodeResolution, len(nodes))
	for _, node := range nodes {
		id := strings.TrimSpace(node.ID)
		if id == "" {
			continue
		}
		res, err := h.resolveWorkflowNode(ctx, node)
		if err != nil {
			return nil, err
		}
		out[id] = res
	}
	return out, nil
}

func (h *workflowHandler) resolveWorkflowNode(ctx context.Context, node workflow.Node) (nodeResolution, error) {
	var res nodeResolution
	kind := node.Operation
	connectorID := strings.TrimSpace(node.ConnectorID)
	if kind == "" {
		if connectorID == "" {
			return res, nil
		}
		kindCtx, cancel := context.WithTimeout(ctx, workflowResolveBudget)
		resolvedKind, lookupErr := connectorKind(kindCtx, h.pool, connectorID)
		cancel()
		if lookupErr != nil {
			if isInvalidConnectorID(lookupErr) {
				return res, nil // No kind: the node fails when it is reached.
			}
			return res, lookupErr
		}
		kind = resolvedKind
	}
	res.kind = kind
	switch kind {
	case workflow.File, workflow.Dataset, workflow.Convert, workflow.Display:
		return res, nil
	case workflow.KindOCR:
		ocrCtx, cancel := context.WithTimeout(ctx, azureocr.ProcessingBudget)
		ocr, ocrErr := resolveOCRConnector(ocrCtx, h.pool, h.ocr.box, connectorID, strings.TrimSpace(node.ModelID))
		cancel()
		if ocrErr != nil {
			res.err = ocrErr
		} else {
			res.ocr = &ocr
		}
	case workflow.KindLLM:
		promptID := strings.TrimSpace(node.PromptID)
		llmCtx, cancel := context.WithTimeout(ctx, llmResolveBudget)
		cfg, promptVersion, llmErr := resolveLLMConnector(llmCtx, h.pool, h.llm.box, connectorID, strings.TrimSpace(node.ModelID), &promptID)
		cancel()
		if llmErr != nil {
			res.err = llmErr
		} else {
			res.llm = &llmNodeResolved{cfg: cfg, promptVersion: promptVersion}
		}
	}
	return res, nil
}

func connectorKind(ctx context.Context, pool *pgxpool.Pool, connectorID string) (string, error) {
	var connector workflow.ConnectorInfo
	err := pool.QueryRow(ctx, `SELECT provider_type, COALESCE(llm_api_mode, '') FROM connectors WHERE id = $1`, connectorID).
		Scan(&connector.ProviderType, &connector.LLMApiMode)
	return connector.Kind(), err
}

func resolveOCRConnector(ctx context.Context, pool *pgxpool.Pool, box *secretbox.Box, connectorID, modelID string) (ocrResolved, error) {
	modelID = strings.TrimSpace(modelID)
	connector, baseURL, apiVersion, ciphertext, err := loadOCRConnector(ctx, pool, connectorID)
	if err != nil {
		return ocrResolved{}, err
	}
	if err := validateOCRSelection(connector, modelID, apiVersion, len(ciphertext)); err != nil {
		return ocrResolved{}, err
	}
	if connector.ProviderType == "azure_foundry" {
		if err := requireEnabledModel(ctx, pool, connectorID, modelID); err != nil {
			return ocrResolved{}, err
		}
	}
	credential, err := decryptCredential(box, ciphertext)
	if err != nil {
		return ocrResolved{}, err
	}
	return ocrResolvedForProvider(connector.ProviderType, baseURL, apiVersion, modelID, credential), nil
}

func loadOCRConnector(ctx context.Context, pool *pgxpool.Pool, connectorID string) (workflow.ConnectorInfo, string, string, []byte, error) {
	var connector workflow.ConnectorInfo
	var baseURL, apiVersion string
	var ciphertext []byte
	err := pool.QueryRow(ctx, `
		SELECT provider_type, base_url, COALESCE(api_version, ''), COALESCE(llm_api_mode, ''), credential_ciphertext
		FROM connectors WHERE id = $1`, connectorID,
	).Scan(&connector.ProviderType, &baseURL, &apiVersion, &connector.LLMApiMode, &ciphertext)
	return connector, baseURL, apiVersion, ciphertext, err
}

func validateOCRSelection(connector workflow.ConnectorInfo, modelID, apiVersion string, credentialLen int) error {
	if connector.Kind() != workflow.KindOCR || credentialLen == 0 {
		return errWrongConnector
	}
	switch connector.ProviderType {
	case "azure_document_intelligence":
		if modelID != "" || apiVersion == "" {
			return errWrongConnector
		}
	case "azure_foundry":
		if modelID == "" {
			return errWrongConnector
		}
	}
	return nil
}

func ocrResolvedForProvider(provider, baseURL, apiVersion, modelID, credential string) ocrResolved {
	if provider == "azure_document_intelligence" {
		return ocrResolved{
			provider: provider,
			azure:    azureocr.Config{BaseURL: baseURL, APIVersion: apiVersion, Credential: credential},
		}
	}
	return ocrResolved{
		provider: provider,
		foundry:  foundryocr.Config{BaseURL: baseURL, Model: modelID, Credential: credential},
	}
}

func resolveLLMConnector(ctx context.Context, pool *pgxpool.Pool, box *secretbox.Box, connectorID, modelID string, promptID *string) (llm.Config, *promptVersionResponse, error) {
	modelID = strings.TrimSpace(modelID)
	connector, baseURL, ciphertext, err := loadLLMConnector(ctx, pool, connectorID)
	if err != nil {
		return llm.Config{}, nil, err
	}
	if connector.Kind() != workflow.KindLLM || connector.LLMApiMode == "" || len(ciphertext) == 0 {
		return llm.Config{}, nil, errWrongConnector
	}
	if err := requireEnabledModel(ctx, pool, connectorID, modelID); err != nil {
		return llm.Config{}, nil, err
	}
	credential, err := decryptCredential(box, ciphertext)
	if err != nil {
		return llm.Config{}, nil, err
	}
	cfg := llm.Config{
		BaseURL:    baseURL,
		APIMode:    connector.LLMApiMode,
		Model:      modelID,
		Credential: credential,
	}
	promptVersion, err := latestPromptForNode(ctx, pool, promptID)
	if err != nil {
		return llm.Config{}, nil, err
	}
	if promptVersion != nil {
		cfg.Prompt = promptVersion.Content
	}
	return cfg, promptVersion, nil
}

func loadLLMConnector(ctx context.Context, pool *pgxpool.Pool, connectorID string) (workflow.ConnectorInfo, string, []byte, error) {
	var connector workflow.ConnectorInfo
	var baseURL string
	var ciphertext []byte
	err := pool.QueryRow(ctx, `
		SELECT provider_type, base_url, COALESCE(llm_api_mode, ''), credential_ciphertext
		FROM connectors WHERE id = $1`, connectorID,
	).Scan(&connector.ProviderType, &baseURL, &connector.LLMApiMode, &ciphertext)
	return connector, baseURL, ciphertext, err
}

func requireEnabledModel(ctx context.Context, pool *pgxpool.Pool, connectorID, modelID string) error {
	var enabled bool
	err := pool.QueryRow(ctx, `
		SELECT enabled FROM connector_models
		WHERE connector_id = $1 AND model_id = $2`, connectorID, modelID,
	).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return errDisabledModel
	}
	if err != nil {
		return err
	}
	if !enabled {
		return errDisabledModel
	}
	return nil
}

func decryptCredential(box *secretbox.Box, ciphertext []byte) (string, error) {
	plain, err := box.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func latestPromptForNode(ctx context.Context, pool *pgxpool.Pool, promptID *string) (*promptVersionResponse, error) {
	if promptID == nil {
		return nil, nil
	}
	id := strings.TrimSpace(*promptID)
	if id == "" {
		return nil, errUnknownPrompt
	}
	promptVersion, err := loadLatestPromptVersion(ctx, pool, id)
	if err != nil || promptVersion != nil {
		return promptVersion, err
	}
	return nil, errUnknownPrompt
}

func loadLatestPromptVersion(ctx context.Context, pool *pgxpool.Pool, promptID string) (*promptVersionResponse, error) {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM prompts WHERE id = $1)`, promptID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	var v promptVersionResponse
	err := pool.QueryRow(ctx, `
		SELECT id, version, content, created_at
		FROM prompt_versions
		WHERE prompt_id = $1
		ORDER BY version DESC
		LIMIT 1`, promptID,
	).Scan(&v.ID, &v.Version, &v.Content, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
