BEGIN TRANSACTION;
CREATE TABLE "DOWNLOADS" (
            "GID" INTEGER PRIMARY KEY NOT NULL,
            "TOKEN" TEXT,
            "TITLE" TEXT,
            "TITLE_JPN" TEXT,
            "THUMB" TEXT,
            "CATEGORY" INTEGER NOT NULL,
            "POSTED" TEXT,
            "UPLOADER" TEXT,
            "RATING" REAL NOT NULL,
            "SIMPLE_LANGUAGE" TEXT,
            "STATE" INTEGER NOT NULL,
            "LEGACY" INTEGER NOT NULL,
            "TIME" INTEGER NOT NULL,
            "LABEL" TEXT,
            "ARCHIVE_URI" TEXT
        );
INSERT INTO "DOWNLOADS" VALUES(101,'test101','导入101 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(102,'test102','导入102 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(103,'test103','导入103 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(104,'test104','导入104 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(105,'test105','导入105 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(106,'test106','导入106 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(107,'test107','导入107 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
INSERT INTO "DOWNLOADS" VALUES(108,'test108','导入108 %_','テストタイトル',NULL,2,NULL,'test_uploader',4.5,'JA',1,0,1234567890,NULL,NULL);
CREATE TABLE "Gallery_Tags" (
            "GID" INTEGER PRIMARY KEY NOT NULL,
            "ROWS" TEXT,
            "ARTIST" TEXT,
            "COSPLAYER" TEXT,
            "CHARACTER" TEXT,
            "FEMALE" TEXT,
            "GROUP" TEXT,
            "LANGUAGE" TEXT,
            "MALE" TEXT,
            "MISC" TEXT,
            "MIXED" TEXT,
            "OTHER" TEXT,
            "PARODY" TEXT,
            "RECLASS" TEXT,
            "CREATE_TIME" INTEGER,
            "UPDATE_TIME" INTEGER
        );
INSERT INTO "Gallery_Tags" VALUES(101,NULL,'zeta',NULL,NULL,'','club','japanese','','one,two,one',NULL,NULL,NULL,NULL,NULL,NULL);
COMMIT;
