package integration_test

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"order-service/migrations"
)

// 必须显式启动。复用商店的数据库配置，但替换项目名、卷名、密码和端口。
// 不接收调用者的数据库地址，也不连接正在运行的商店。
func TestShopPersistence(t *testing.T) {
	if os.Getenv("TEST_SHOP_RESTART") != "1" {
		t.Skip("make shop-restart-test")
	}
	project := "shiwu-check-" + strings.ToLower(rand.Text())
	volume := project + "-data"
	password := rand.Text()
	overlay := filepath.Join(t.TempDir(), "test.yaml")
	if err := os.WriteFile(overlay, []byte(`services:
  db:
    ports: ["127.0.0.1::5432"]
volumes:
  shop_pg:
    name: `+volume+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"compose", "--project-name", project, "--env-file", "/dev/null",
		"-f", "../deployments/monitor/compose.yaml", "-f", overlay}
	docker := func(parts ...string) string {
		t.Helper()
		c := exec.Command("docker", parts...)
		c.Env = append(os.Environ(), "POSTGRES_PASSWORD="+password, "HTTP_ADDR=127.0.0.1:18080")
		for _, key := range []string{"ALICE_TOKEN", "BOB_TOKEN", "MERCHANT_TOKEN", "SUPPORT_TOKEN", "GRAFANA_PASSWORD", "REDIS_PASSWORD", "MQ_PASSWORD"} {
			c.Env = append(c.Env, key+"="+rand.Text())
		}
		out, err := c.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Log(string(exit.Stderr))
			}
			t.Fatal("Docker 操作失败", parts[0], err)
		}
		return strings.TrimSpace(string(out))
	}
	compose := func(cmd ...string) string { return docker(append(args, cmd...)...) }
	// 在做任何写入前，确认覆盖配置真的生效。不能只依赖 -p，外部卷不跟随项目名前缀。
	var cfg struct {
		Volumes map[string]struct {
			Name     string
			External bool
		}
		Services map[string]struct {
			Volumes []struct{ Type, Source, Target string }
		}
	}
	if err := json.Unmarshal([]byte(compose("config", "--format", "json")), &cfg); err != nil {
		t.Fatal(err)
	}
	mount := cfg.Services["db"].Volumes
	v := cfg.Volumes["shop_pg"]
	if !v.External || v.Name != volume || len(mount) != 1 || mount[0].Type != "volume" || mount[0].Source != "shop_pg" || mount[0].Target != "/var/lib/postgresql/data" {
		t.Fatal("数据库未绑定本次专用测试卷，拒绝启动")
	}
	docker("volume", "create", volume)
	t.Cleanup(func() { docker("volume", "rm", volume) })
	t.Cleanup(func() { compose("down") })

	// 每一轮都销毁旧数据库容器，重新建立连接池、执行迁移和演示商品初始化、签发新会话。
	var previous string
	start := func() lab {
		t.Helper()
		compose("up", "--wait", "--force-recreate", "--no-deps", "-d", "db")
		id := compose("ps", "-q", "db")
		if id == "" || id == previous {
			t.Fatal("数据库容器没有更换")
		}
		previous = id
		addr := compose("port", "db", "5432")
		if !strings.HasPrefix(addr, "127.0.0.1:") {
			t.Fatal("数据库未限制在本机")
		}
		db, err := pgxpool.New(t.Context(), "postgres://orders:"+password+"@"+addr+"/orders?sslmode=disable")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		if err = migrations.Apply(t.Context(), db, true); err != nil {
			t.Fatal(err)
		}
		l := lab{db: db}
		l.restartAgent(t, nil)
		return l
	}
	l := start()
	expect(t, l.checkout("a", "", "first", basket), 201)
	expect(t, l.checkout("a", "", "second", basket), 201)
	readRun(t, l.runRequest("a", "", `{"order_id":1}`))
	readRun(t, l.runRequest("a", "", `{"order_id":2}`))
	running := l.advance(t, 1, "step", 0)
	review := l.advance(t, 2, "step", 0)
	for i := 1; i < 3; i++ {
		review = l.advance(t, 2, "step", i)
	}
	if running.Phase != "running" || review.Phase != "review" {
		t.Fatal("测试前置状态错误")
	}
	l.reconcile(t, 8, 1, 4, 2)
	l.db.Close()

	l = start()
	if !reflect.DeepEqual(running, readRun(t, l.runRequest("a", "/1", ""))) || !reflect.DeepEqual(review, readRun(t, l.runRequest("a", "/2", ""))) {
		t.Fatal("数据库重建后订单快照、检查点或审批状态发生变化")
	}
	expect(t, l.runRequest("b", "/2", ""), 404)
	expect(t, l.checkout("a", "", "first", basket), 200)
	l.reconcile(t, 8, 1, 4, 2)
	l.advance(t, 1, "step", 1)
	resumed := l.advance(t, 1, "step", 2)
	done := l.advance(t, 2, "approve", 3)
	if resumed.Phase != "review" || done.Phase != "done" {
		t.Fatal("恢复后未按版本推进")
	}
	l.reconcile(t, 9, 3, 6, 3)
	l.db.Close()

	l = start()
	if !reflect.DeepEqual(done, l.advance(t, 2, "approve", 3)) || !reflect.DeepEqual(resumed, readRun(t, l.runRequest("a", "/1", ""))) {
		t.Fatal("已批准结果或待审批任务丢失")
	}
	l.reconcile(t, 9, 3, 6, 3)
	// 新记录的订单号、任务号也必须继续递增，不能覆盖旧快照。
	expect(t, l.checkout("a", "", "third", basket), 201)
	if r := readRun(t, l.runRequest("a", "", `{"order_id":3}`)); r.ID != 3 {
		t.Fatal("任务编号未延续")
	}
	l.reconcile(t, 8, 1, 8, 4)
	t.Log("两次重建通过，检查点、人工审批、重复提交、库存流水、Outbox 和自增编号符合预期")
}
