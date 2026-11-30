ALTER TABLE platform_config_versions DROP CONSTRAINT platform_config_versions_namespace_check,
    ADD CHECK (namespace IN ('storage','mail','oauth','platform','ai-openrouter','ai-replicate','ai-falai'));
ALTER TABLE platform_config_current DROP CONSTRAINT platform_config_current_namespace_check,
    ADD CHECK (namespace IN ('storage','mail','oauth','platform','ai-openrouter','ai-replicate','ai-falai'));
ALTER TABLE platform_config_probes DROP CONSTRAINT platform_config_probes_namespace_check,
    ADD CHECK (namespace IN ('storage','mail','oauth','platform','ai-openrouter','ai-replicate','ai-falai'));
ALTER TABLE platform_config_audit_events DROP CONSTRAINT platform_config_audit_events_namespace_check,
    ADD CHECK (namespace IN ('storage','mail','oauth','platform','ai-openrouter','ai-replicate','ai-falai'));

ALTER TABLE platform_config_versions ADD COLUMN ai_key_ciphertext bytea;
