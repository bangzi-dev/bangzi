# ja terminology

Decisions made for ja (PR #69). One file per language: adding a language creates a new file here and one index line in `../SKILL.md` — see the Terminology log section there for why tables do not live in SKILL.md.

| Concept | ja | Not |
|---|---|---|
| monitor | 監視項目 | モニター, 監視対象 |
| status page / status | ステータスページ / ステータス | 状態ページ (mixed use) |
| detection location | 検出地点 | 検知地点 |
| probe (remote/new) | プローブ | 探針 |
| availability / uptime | 可用性 / 稼働率 | 稼働時間率 |
| pending (status) | 保留中 (console) / 確認中 (status page) | 保留 |
| at least (quorum prefix) | 少なくとも | 以上 (suffix — never before a number) |
| checked every … | {interval} ごとにチェック | 毎 {interval} チェック |
| updated / last updated | 更新日時 | 最終更新 (used for `lastUpdated` label instead) |
| incident fragment (status page) | 継続 / ダウン中 / 開始 | 継続時間 / ダウン継続中 / 開始日時 (template fragments before a value — keep them short prepositions, not noun phrases) |
| incident | インシデント | 障害 (reserved for announcements) |
| maintenance window | メンテナンス期間 | 定期メンテナンス枠 |
| token | トークン | 権杖 |
| certificate | 証明書 | 証書 |
| domain | ドメイン | 域名 |
| field | フィールド | 欄 |
| repository | リポジトリ | 倉庫 |
| registry | レジストリ | 登録表 |
| currently up for | 稼働継続時間 | 継続稼働中 |
| rollback | ロールバック | 巻き戻し |
| delete / remove (destructive) | 削除 | 削除しますか？ form |
