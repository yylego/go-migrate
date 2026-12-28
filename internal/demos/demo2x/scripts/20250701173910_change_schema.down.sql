ALTER TABLE "infos" ALTER COLUMN "cate" TYPE bigint USING "cate"::bigint;

ALTER TABLE "users" ALTER COLUMN "score" TYPE decimal USING "score"::decimal;
