ALTER TABLE "infos" ALTER COLUMN "cate" TYPE text USING "cate"::text;

ALTER TABLE "users" ALTER COLUMN "rank" TYPE bigint USING "rank"::bigint;
