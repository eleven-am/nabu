CREATE TABLE "mcp_bank_requests" (
  "id" TEXT NOT NULL,
  "user_id" TEXT NOT NULL,
  "bank" TEXT NOT NULL,
  "country" TEXT NOT NULL,
  "state" TEXT NOT NULL,
  "sealed_url" BLOB NOT NULL,
  "expires_at" INTEGER NOT NULL,
  CONSTRAINT "pk_mcp_bank_requests" PRIMARY KEY ("id"),
  CONSTRAINT "fk_mcp_bank_requests_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE NOT DEFERRABLE,
  CONSTRAINT "ck_mcp_bank_requests_state_string_length_255aca6a83" CHECK (("state" IS NULL OR length("state") <= 16)),
  CONSTRAINT "ck_mcp_bank_requests_id_uuid_2909d72517" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_mcp_bank_requests_bank_string_length_392b208132" CHECK (("bank" IS NULL OR length("bank") <= 200)),
  CONSTRAINT "ck_mcp_bank_requests_user_id_uuid_57d9f05ea0" CHECK (("user_id" IS NULL OR (length("user_id") = 36 AND lower("user_id") = "user_id" AND substr("user_id", 9, 1) = '-' AND substr("user_id", 14, 1) = '-' AND substr("user_id", 19, 1) = '-' AND substr("user_id", 24, 1) = '-' AND "user_id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_mcp_bank_requests_country_string_length_792179f90a" CHECK (("country" IS NULL OR length("country") <= 2)),
  CONSTRAINT "ck_mcp_bank_requests_expires_at_datetime_dc3534e8ad" CHECK (("expires_at" IS NULL OR "expires_at" % 1 = 0))
) STRICT;
CREATE INDEX "idx_mcp_bank_requests_user_id" ON "mcp_bank_requests" ("user_id" ASC);
