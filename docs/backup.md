# DB のバックアップと復元

backend が `data/backup/` に SQLite の完全なコピーを作り、`integrity_check` を通ったものだけを残す。`BACKUP_DIR` が空なら作らない。

- `nazobu-YYYYMMDD.db`: 日次。日本時間で日付が変わってから1時間以内に作る。停止していた日の分は作らず、次の起動時にその日の分を作る
- `nazobu-YYYYMMDD-before-migration-vN.db`: 未適用のマイグレーションがあるとき、適用の直前に作る。失敗したらマイグレーションも行わない。同じ日付・版のものがあれば上書きしない

バックアップがある日付のうち新しい 7 日分を残し、新しいバックアップに成功したときだけ古いものを消す。失敗すると `backup failed` の ERROR ログが残る。

全ユーザーの表示名や Discord ID を含むので、NAS の共有フォルダは管理者だけが読める権限にする。

## NAS の外への保管

Hyper Backup では `data/backup/` だけを対象にする。稼働中の `data/db/` は、書き込み途中の状態でコピーされると復元できないことがある。

## 復元

```
dc="sudo docker compose -f compose.yaml -f compose.prod.yaml"
$dc stop backend
sudo mv data/db data/db.broken
sudo mkdir data/db
sudo cp data/backup/nazobu-YYYYMMDD.db data/db/nazobu.db
$dc start backend
```

`nazobu.db` だけを差し替えないこと。古い `-wal` ファイルが残っていると、復元した DB に適用されて壊れる。
