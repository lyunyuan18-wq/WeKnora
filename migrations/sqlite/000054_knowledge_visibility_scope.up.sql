ALTER TABLE knowledges ADD COLUMN visibility_scope TEXT
    CONSTRAINT ck_knowledges_visibility_scope CHECK (
        visibility_scope IN ('general', 'sales', 'editorial', 'security_services', 'development', 'board')
    );
