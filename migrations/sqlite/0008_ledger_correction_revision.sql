CREATE TABLE "ledger_revisions" (
  "id" TEXT NOT NULL,
  "revision" INTEGER NOT NULL,
  "applied_revision" INTEGER NOT NULL DEFAULT 0,
  CONSTRAINT "pk_ledger_revisions" PRIMARY KEY ("id"),
  CONSTRAINT "fk_ledger_revisions_id" FOREIGN KEY ("id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE NOT DEFERRABLE,
  CONSTRAINT "ck_ledger_revisions_id_uuid_fc901d989f" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*')))
) STRICT;
