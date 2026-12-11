-- +goose Up
ALTER TABLE connectors DROP CONSTRAINT connectors_provider_api_version_check;

ALTER TABLE connectors ADD CONSTRAINT connectors_provider_api_version_check
    CHECK (
        (provider_type = 'web_request' AND api_version IS NULL AND llm_api_mode IS NULL)
        OR (
            provider_type = 'azure_document_intelligence'
            AND api_version IS NOT NULL
            AND btrim(api_version) <> ''
            AND llm_api_mode IS NULL
        )
        OR (
            provider_type IN ('openai', 'openai_compatible')
            AND api_version IS NULL
            AND llm_api_mode IN ('responses', 'chat_completions')
        )
        OR (
            provider_type = 'azure_foundry'
            AND api_version IS NULL
            AND (llm_api_mode IS NULL OR llm_api_mode = 'chat_completions')
        )
    );

-- +goose Down
-- Refuse rollback while a Foundry LLM Connector exists.
ALTER TABLE connectors DROP CONSTRAINT connectors_provider_api_version_check;

ALTER TABLE connectors ADD CONSTRAINT connectors_provider_api_version_check
    CHECK (
        (provider_type = 'web_request' AND api_version IS NULL AND llm_api_mode IS NULL)
        OR (
            provider_type = 'azure_document_intelligence'
            AND api_version IS NOT NULL
            AND btrim(api_version) <> ''
            AND llm_api_mode IS NULL
        )
        OR (
            provider_type IN ('openai', 'openai_compatible')
            AND api_version IS NULL
            AND llm_api_mode IN ('responses', 'chat_completions')
        )
        OR (
            provider_type = 'azure_foundry'
            AND api_version IS NULL
            AND llm_api_mode IS NULL
        )
    );
