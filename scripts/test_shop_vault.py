"""使用内网 S3Mock 和虚构数据测试，不读取本机密码、订单或 S3 设置。"""
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time
import unittest

import shop_db as db
import shop_vault as vault

MOCK = "adobe/s3mock@sha256:ab01a6946750f451ca215a47e91030695b260e4003b8a5a6201d25029b8fca92"


class VaultTest(unittest.TestCase):
    def setUp(self):
        os.umask(0o077)
        # macOS 系统临时目录未必允许 Docker 挂载。使用项目内的独立临时目录。
        Path(".local").mkdir(mode=0o700, exist_ok=True)
        tmp = tempfile.TemporaryDirectory(dir=".local")
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.config = self.tmp / "s3.json"
        self.settings = {"repository": "s3:https://objects/shiwu/backups",
                         "access_key": "example", "secret_key": secrets.token_hex(20)}
        self.config.write_text(json.dumps(self.settings))

    def test_guard(self):
        for repo in ["s3:http://objects/bucket/orders", "s3:https://user:password@objects/bucket/orders",
                     "s3:https://objects/bucket", "s3:https://objects/bucket/../other"]:
            self.config.write_text(json.dumps(dict(self.settings, repository=repo)))
            with self.assertRaises(RuntimeError):
                vault.Vault(self.tmp, "s3")
        self.config.write_text(json.dumps(self.settings))
        self.config.chmod(0o644)
        with self.assertRaises(RuntimeError):
            vault.Vault(self.tmp, "s3")
        for value in ["latest", "deadbeef", None, "--help", "../archive"]:
            with self.assertRaises(RuntimeError):
                vault.snapshot_id(value)

    def test_roundtrip(self):
        network = "shiwu-vault-" + secrets.token_hex(8)
        db.docker("network", "create", "--internal", network)
        self.addCleanup(db.docker, "network", "rm", network)
        server = db.docker("run", "-d", "--rm", "--network", network, "--network-alias", "objects",
                           "-e", "initialBuckets=shiwu", "-e", "COM_ADOBE_TESTING_S3MOCK_STORE_INITIAL_BUCKETS=shiwu",
                           MOCK).decode().strip()
        self.addCleanup(db.docker, "stop", server)
        repo = vault.Vault(self.tmp, "s3")
        # 明文 HTTP 仅存在于没有外网和宿主机端口的测试网络，生产配置强制 HTTPS。
        repo.network = network
        repo.repo = "s3:http://objects:9090/shiwu/backups"
        with db.isolated() as source:
            db.docker("exec", "-i", source, *db.PSQL, input=b"""
                CREATE TABLE orders(id serial PRIMARY KEY);
                CREATE TABLE checkouts(id serial PRIMARY KEY);
                CREATE TABLE agent_runs(id serial PRIMARY KEY, phase text);
                CREATE TABLE inventory_log(id serial PRIMARY KEY);
                CREATE TABLE order_outbox(id serial PRIMARY KEY);
                INSERT INTO checkouts DEFAULT VALUES;
                INSERT INTO agent_runs(phase) VALUES ('review');
            """)
            archive = db.dump(self.tmp, source)
            expected = db.fingerprint(source)
        for _ in range(60):
            if b"Started S3Mock" in db.docker("logs", server, stderr=subprocess.STDOUT):
                break
            time.sleep(1)
        else:
            self.fail("S3Mock 启动超时")
        repo.init()
        ident = repo.upload(archive)
        self.assertEqual([row[1] for row in repo.snapshots()], [ident])
        restored = vault.verify(repo, ident, self.tmp, archive)
        with db.isolated() as target:
            db.restore(target, restored)
            self.assertEqual(expected, db.fingerprint(target))
        with self.assertRaises(RuntimeError):
            repo.download("0" * 64, self.tmp / "missing")
        bad = self.tmp / "bad.dump"
        bad.write_bytes(b"broken")
        bad_id = repo.upload(bad)
        with tempfile.TemporaryDirectory() as path, self.assertRaises(subprocess.CalledProcessError):
            vault.verify(repo, bad_id, Path(path))
        with tempfile.TemporaryDirectory() as path, self.assertRaisesRegex(RuntimeError, "不一致"):
            vault.verify(repo, ident, Path(path), bad)
        repo.password.write_text(secrets.token_urlsafe(32))
        with self.assertRaises(RuntimeError):
            repo.snapshots()


if __name__ == "__main__":
    unittest.main(verbosity=2)
