INSERT INTO site_design_configs (environment, scope_type, scope_id, locale, theme_key, template_key, status, version, effective_at, reason, idempotency_key)
SELECT coalesce(current_setting('app.environment', true), 'development'), 'global', 'global', locale, 'saasforge-default', 'default', 'published', 1, now(), 'initial SaaSForge global design', 'bootstrap-global-v1-' || locale
FROM (VALUES ('zh-CN'), ('en-US')) AS locales(locale)
WHERE NOT EXISTS (
    SELECT 1 FROM site_design_configs existing
    WHERE existing.environment = coalesce(current_setting('app.environment', true), 'development')
      AND existing.scope_type = 'global' AND existing.scope_id = 'global'
      AND existing.locale = locales.locale AND existing.status = 'published'
);
