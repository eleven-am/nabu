CREATE TABLE "_golem_tmp_users_3eaabf8cc7d4" (
  "id" TEXT NOT NULL,
  "username" TEXT NOT NULL,
  "email" TEXT,
  "password_hash" TEXT NOT NULL,
  "role" TEXT NOT NULL DEFAULT 'member',
  "credential_version" INTEGER NOT NULL DEFAULT 0,
  "external_issuer" TEXT,
  "external_subject" TEXT,
  "created_at" INTEGER NOT NULL,
  "updated_at" INTEGER NOT NULL,
  CONSTRAINT "pk_users" PRIMARY KEY ("id"),
  CONSTRAINT "uq_users_email" UNIQUE ("email"),
  CONSTRAINT "uq_users_username" UNIQUE ("username"),
  CONSTRAINT "uq_users_external_identity" UNIQUE ("external_issuer", "external_subject"),
  CONSTRAINT "ck_users_id_uuid_1864dde18b" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_users_email_string_length_4f1799df74" CHECK (("email" IS NULL OR length("email") <= 254)),
  CONSTRAINT "ck_users_external_subject_string_length_7e6f27e08f" CHECK (("external_subject" IS NULL OR length("external_subject") <= 255)),
  CONSTRAINT "ck_users_created_at_datetime_9bd2f0c9f0" CHECK (("created_at" IS NULL OR "created_at" % 1 = 0)),
  CONSTRAINT "ck_users_credential_version_int32_b111946421" CHECK (("credential_version" IS NULL OR "credential_version" BETWEEN -2147483648 AND 2147483647)),
  CONSTRAINT "ck_users_external_issuer_string_length_b3dea6d6ab" CHECK (("external_issuer" IS NULL OR length("external_issuer") <= 512)),
  CONSTRAINT "ck_users_username_string_length_bd1f5d7b3d" CHECK (("username" IS NULL OR length("username") <= 64)),
  CONSTRAINT "ck_users_role_enum_c8f88a3a93" CHECK (("role" IS NULL OR "role" IN ('admin', 'member'))),
  CONSTRAINT "ck_users_updated_at_datetime_d071c2834e" CHECK (("updated_at" IS NULL OR "updated_at" % 1 = 0)),
  CONSTRAINT "ck_users_password_hash_string_length_fbcc9fec97" CHECK (("password_hash" IS NULL OR length("password_hash") <= 255))
) STRICT;
INSERT INTO "_golem_tmp_users_3eaabf8cc7d4" ("id", "username", "email", "password_hash", "role", "credential_version", "created_at", "updated_at") SELECT "id", "username", "email", "password_hash", "role", "credential_version", "created_at", "updated_at" FROM "users";
DROP TABLE "users";
ALTER TABLE "_golem_tmp_users_3eaabf8cc7d4" RENAME TO "users";
