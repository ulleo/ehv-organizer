BEGIN TRANSACTION;
CREATE TABLE config (
	"key" VARCHAR(256) NOT NULL,
	value TEXT,
	updated_at DATETIME NOT NULL,
	PRIMARY KEY ("key")
);
CREATE TABLE manga (
	gid VARCHAR(64) NOT NULL,
	token VARCHAR(128),
	title VARCHAR(512) NOT NULL,
	title_japanese VARCHAR(512),
	final_title VARCHAR(512),
	sub_title VARCHAR(512),
	target_folder VARCHAR(256),
	url VARCHAR(1024),
	source_path VARCHAR(1024) NOT NULL,
	category VARCHAR(128),
	language VARCHAR(64),
	status VARCHAR(32) NOT NULL,
	packed_path VARCHAR(1024),
	notes TEXT,
	is_special BOOLEAN DEFAULT '0' NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	PRIMARY KEY (gid)
);
INSERT INTO "manga" VALUES('ehv:106','test106','导入106 %_','テストタイトル','整理106',NULL,'作者',NULL,'downloads/106-原题106','Manga','JA','organized','作者/整理106.cbz','改过备注，还没重打',0,'2026-12-19 09:33:01.517922','2026-12-19 09:33:01.554019');
INSERT INTO "manga" VALUES('ehv:101','test101','导入101 %_','テストタイトル','Café|A & B:问?',NULL,'作者',NULL,'downloads/101-原题101','Manga','JA','packed','作者/Café・A & B_问_.cbz','手工 <101> & ''备注''',0,'2026-12-19 09:33:01.518496','2026-12-19 09:33:01.532997');
INSERT INTO "manga" VALUES('ehv:107','test107','导入107 %_','テストタイトル','Café|A & B:问?',NULL,'作者',NULL,'downloads/107-原题107','Manga','JA','packed','作者/Café・A & B_问_ [ehv_107].cbz','手工 <107> & ''备注''',0,'2026-12-19 09:33:01.521145','2026-12-19 09:33:01.552365');
INSERT INTO "manga" VALUES('ehv:102','test102','导入102 %_','テストタイトル','整理102','插曲102','作者',NULL,'downloads/102-原题102','Manga','JA','packed','作者/四季/1.cbz','手工 <102> & ''备注''',0,'2026-12-19 09:33:01.521358','2026-12-19 09:33:01.537003');
INSERT INTO "manga" VALUES('ehv:104','test104','导入104 %_','テストタイトル','整理104','插曲104','作者',NULL,'downloads/104-原题104','Manga','JA','packed','作者/四季/SP04 插曲104.cbz','手工 <104> & ''备注''',1,'2026-12-19 09:33:01.521569','2026-12-19 09:33:01.543539');
INSERT INTO "manga" VALUES('ehv:103','test103','导入103 %_','テストタイトル','整理103','插曲103','作者',NULL,'downloads/103-原题103','Manga','JA','packed','作者/四季/2-3.cbz','手工 <103> & ''备注''',0,'2026-12-19 09:33:01.521748','2026-12-19 09:33:01.540135');
INSERT INTO "manga" VALUES('ehv:108','test108','导入108 %_','テストタイトル',NULL,NULL,NULL,NULL,'downloads/108-原题108','Manga','JA','pending',NULL,NULL,0,'2026-12-19 09:33:01.521934','2026-12-19 09:33:01.521935');
INSERT INTO "manga" VALUES('ehv:105','test105','导入105 %_','テストタイトル','整理105',NULL,'作者',NULL,'downloads/105-原题105','Manga','JA','packed','作者/整理105.cbz','手工 <105> & ''备注''',0,'2026-12-19 09:33:01.522195','2026-12-19 09:33:01.546670');
CREATE TABLE manga_series (
	manga_gid VARCHAR(64) NOT NULL,
	series_id INTEGER NOT NULL,
	chapter VARCHAR(32),
	sort_order INTEGER,
	PRIMARY KEY (manga_gid, series_id),
	FOREIGN KEY(manga_gid) REFERENCES manga (gid),
	FOREIGN KEY(series_id) REFERENCES series (id)
);
INSERT INTO "manga_series" VALUES('ehv:102',42,'1',8);
INSERT INTO "manga_series" VALUES('ehv:103',42,'2-3',7);
INSERT INTO "manga_series" VALUES('ehv:104',42,'4',6);
CREATE TABLE series (
	id INTEGER NOT NULL,
	name VARCHAR(256) NOT NULL,
	description TEXT,
	target_folder VARCHAR(256),
	created_at DATETIME NOT NULL,
	PRIMARY KEY (id)
);
INSERT INTO "series" VALUES(42,'四季','说明','作者','2026-12-19 09:33:01.523864');
CREATE TABLE tag_definitions (
	id INTEGER NOT NULL,
	namespace VARCHAR(64) NOT NULL,
	name VARCHAR(128) NOT NULL,
	display_name VARCHAR(256),
	source VARCHAR(32) NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	PRIMARY KEY (id),
	CONSTRAINT uq_tag_namespace_name UNIQUE (namespace, name)
);
INSERT INTO "tag_definitions" VALUES(1,'artist','zeta',NULL,'ehtagtranslation','2026-12-19 09:33:01.519210','2026-12-19 09:33:01.519211');
INSERT INTO "tag_definitions" VALUES(2,'group','club',NULL,'ehtagtranslation','2026-12-19 09:33:01.519838','2026-12-19 09:33:01.519839');
INSERT INTO "tag_definitions" VALUES(3,'language','japanese',NULL,'ehtagtranslation','2026-12-19 09:33:01.520153','2026-12-19 09:33:01.520154');
INSERT INTO "tag_definitions" VALUES(4,'tag','one',NULL,'ehtagtranslation','2026-12-19 09:33:01.520465','2026-12-19 09:33:01.520466');
INSERT INTO "tag_definitions" VALUES(5,'tag','two',NULL,'ehtagtranslation','2026-12-19 09:33:01.520766','2026-12-19 09:33:01.520767');
INSERT INTO "tag_definitions" VALUES(6,'artist','alpha','![](icon) 甲 & 乙','user','2026-12-19 09:33:01.525915','2026-12-19 09:33:01.525916');
INSERT INTO "tag_definitions" VALUES(7,'cosplayer','echo',NULL,'ehtagtranslation','2026-12-19 09:33:01.525917','2026-12-19 09:33:01.525917');
INSERT INTO "tag_definitions" VALUES(8,'character','beta',NULL,'ehtagtranslation','2026-12-19 09:33:01.525917','2026-12-19 09:33:01.525918');
CREATE TABLE tags (
	id INTEGER NOT NULL,
	manga_gid VARCHAR(64) NOT NULL,
	tag_def_id INTEGER NOT NULL,
	origin VARCHAR(16),
	created_at DATETIME NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(manga_gid) REFERENCES manga (gid),
	FOREIGN KEY(tag_def_id) REFERENCES tag_definitions (id)
);
INSERT INTO "tags" VALUES(1,'ehv:101',1,'ehviewer','2026-12-19 09:33:01.519577');
INSERT INTO "tags" VALUES(2,'ehv:101',2,'ehviewer','2026-12-19 09:33:01.519999');
INSERT INTO "tags" VALUES(3,'ehv:101',3,'ehviewer','2026-12-19 09:33:01.520295');
INSERT INTO "tags" VALUES(4,'ehv:101',4,'ehviewer','2026-12-19 09:33:01.520601');
INSERT INTO "tags" VALUES(5,'ehv:101',5,'ehviewer','2026-12-19 09:33:01.520915');
INSERT INTO "tags" VALUES(6,'ehv:101',6,'manual','2026-12-19 09:33:01.526199');
INSERT INTO "tags" VALUES(7,'ehv:101',7,'exhentai','2026-12-19 09:33:01.526200');
INSERT INTO "tags" VALUES(8,'ehv:101',8,NULL,'2026-12-19 09:33:01.526200');
COMMIT;
