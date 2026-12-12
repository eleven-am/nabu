CREATE TABLE "tab_members" (
  "id" TEXT NOT NULL,
  "user_id" TEXT NOT NULL,
  "tab_id" TEXT NOT NULL,
  "record_id" TEXT NOT NULL,
  "created_at" INTEGER NOT NULL,
  "golem_version" INTEGER NOT NULL DEFAULT 0,
  CONSTRAINT "pk_tab_members" PRIMARY KEY ("id"),
  CONSTRAINT "uq_tab_members_tab_record" UNIQUE ("tab_id", "record_id"),
  CONSTRAINT "fk_tab_members_tab_id" FOREIGN KEY ("tab_id") REFERENCES "tabs" ("id") ON UPDATE NO ACTION ON DELETE CASCADE NOT DEFERRABLE,
  CONSTRAINT "fk_tab_members_record_id" FOREIGN KEY ("record_id") REFERENCES "records" ("id") ON UPDATE NO ACTION ON DELETE CASCADE NOT DEFERRABLE,
  CONSTRAINT "ck_tab_members_id_uuid_118d7a06fc" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_tab_members_tab_id_uuid_39ee82f4cd" CHECK (("tab_id" IS NULL OR (length("tab_id") = 36 AND lower("tab_id") = "tab_id" AND substr("tab_id", 9, 1) = '-' AND substr("tab_id", 14, 1) = '-' AND substr("tab_id", 19, 1) = '-' AND substr("tab_id", 24, 1) = '-' AND "tab_id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_tab_members_record_id_uuid_924cd6732f" CHECK (("record_id" IS NULL OR (length("record_id") = 36 AND lower("record_id") = "record_id" AND substr("record_id", 9, 1) = '-' AND substr("record_id", 14, 1) = '-' AND substr("record_id", 19, 1) = '-' AND substr("record_id", 24, 1) = '-' AND "record_id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_tab_members_created_at_datetime_a038ede973" CHECK (("created_at" IS NULL OR "created_at" % 1 = 0)),
  CONSTRAINT "ck_tab_members_user_id_uuid_e43f6eb8c4" CHECK (("user_id" IS NULL OR (length("user_id") = 36 AND lower("user_id") = "user_id" AND substr("user_id", 9, 1) = '-' AND substr("user_id", 14, 1) = '-' AND substr("user_id", 19, 1) = '-' AND substr("user_id", 24, 1) = '-' AND "user_id" NOT GLOB '*[^0-9a-f-]*')))
) STRICT;
CREATE INDEX "idx_tab_members_user_record" ON "tab_members" ("user_id" ASC, "record_id" ASC);
CREATE TABLE "tabs" (
  "id" TEXT NOT NULL,
  "user_id" TEXT NOT NULL,
  "name" TEXT NOT NULL,
  "note" TEXT,
  "created_at" INTEGER NOT NULL,
  "updated_at" INTEGER NOT NULL,
  "golem_version" INTEGER NOT NULL DEFAULT 0,
  CONSTRAINT "pk_tabs" PRIMARY KEY ("id"),
  CONSTRAINT "ck_tabs_name_string_length_0edab6cfe0" CHECK (("name" IS NULL OR length("name") <= 80)),
  CONSTRAINT "ck_tabs_user_id_uuid_4dd36e8699" CHECK (("user_id" IS NULL OR (length("user_id") = 36 AND lower("user_id") = "user_id" AND substr("user_id", 9, 1) = '-' AND substr("user_id", 14, 1) = '-' AND substr("user_id", 19, 1) = '-' AND substr("user_id", 24, 1) = '-' AND "user_id" NOT GLOB '*[^0-9a-f-]*'))),
  CONSTRAINT "ck_tabs_updated_at_datetime_ab16e8ff45" CHECK (("updated_at" IS NULL OR "updated_at" % 1 = 0)),
  CONSTRAINT "ck_tabs_note_string_length_b49f67ed41" CHECK (("note" IS NULL OR length("note") <= 280)),
  CONSTRAINT "ck_tabs_created_at_datetime_bb341f884b" CHECK (("created_at" IS NULL OR "created_at" % 1 = 0)),
  CONSTRAINT "ck_tabs_id_uuid_c7986527d0" CHECK (("id" IS NULL OR (length("id") = 36 AND lower("id") = "id" AND substr("id", 9, 1) = '-' AND substr("id", 14, 1) = '-' AND substr("id", 19, 1) = '-' AND substr("id", 24, 1) = '-' AND "id" NOT GLOB '*[^0-9a-f-]*')))
) STRICT;
CREATE INDEX "idx_tabs_user_created" ON "tabs" ("user_id" ASC, "created_at" ASC);
