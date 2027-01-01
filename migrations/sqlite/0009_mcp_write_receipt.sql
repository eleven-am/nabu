CREATE TABLE "mcp_write_receipts" (
  "id" TEXT NOT NULL,
  "user_id" TEXT NOT NULL,
  "key_hash" TEXT NOT NULL,
  "credential" TEXT NOT NULL,
  "binding" TEXT NOT NULL,
  "created_at" INTEGER NOT NULL,
  "expires_at" INTEGER NOT NULL,
  CONSTRAINT "pk_mcp_write_receipts" PRIMARY KEY ("id"),
  CONSTRAINT "uq_mcp_write_receipts_user_key" UNIQUE ("user_id", "key_hash"),
  CONSTRAINT "fk_mcp_write_receipts_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE NOT DEFERRABLE,
  CONSTRAINT "ck_mcp_write_receipts_id_uuid_04543a6a24" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_mcp_write_receipts_binding_string_length_0b1a1a3857" CHECK (("binding" IS NULL OR length("binding") <= 64)),
  CONSTRAINT "ck_mcp_write_receipts_expires_at_datetime_24b7f0780a" CHECK (("expires_at" IS NULL OR "expires_at" % 1 = 0)),
  CONSTRAINT "ck_mcp_write_receipts_key_hash_string_length_4a5568e8cc" CHECK (("key_hash" IS NULL OR length("key_hash") <= 64)),
  CONSTRAINT "ck_mcp_write_receipts_created_at_datetime_615d46fdc6" CHECK (("created_at" IS NULL OR "created_at" % 1 = 0)),
  CONSTRAINT "ck_mcp_write_receipts_credential_string_length_679be67bb3" CHECK (("credential" IS NULL OR length("credential") <= 64)),
  CONSTRAINT "ck_mcp_write_receipts_user_id_uuid_8f3fda0860" CHECK (("user_id" IS NULL OR (length("user_id") = 36 AND lower("user_id") = "user_id" AND substr("user_id", 9, 1) = '-' AND substr("user_id", 14, 1) = '-' AND substr("user_id", 19, 1) = '-' AND substr("user_id", 24, 1) = '-' AND "user_id" NOT GLOB '*[^0-9a-f-]*')))
) STRICT;
