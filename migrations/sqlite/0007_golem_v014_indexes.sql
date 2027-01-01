CREATE INDEX "idx_payee_rules_category_id" ON "payee_rules" ("category_id" ASC);
CREATE INDEX "idx_corrections_category_id" ON "corrections" ("category_id" ASC);
CREATE INDEX "idx_tab_members_record_id" ON "tab_members" ("record_id" ASC);
CREATE INDEX "idx_events_category_id" ON "events" ("category_id" ASC);
CREATE INDEX "idx_records_event_id" ON "records" ("event_id" ASC);
CREATE INDEX "idx_alerts_series_id" ON "alerts" ("series_id" ASC);
CREATE INDEX "idx_accounts_bank_session_id" ON "accounts" ("bank_session_id" ASC);
