package db

import (
	"fmt"
	"testing"
	"time"
)

// TestCollectionLifecycle 走通「命名合集 + FOFA 资产同步」的 DB 层闭环：建资产 →
// 建合集（nkey 去重）→ 加成员（跳过不存在资产）→ 列表计数 → 任务按合集目标创建
// （task_scope kind='collection' + task_ids 快照 + 来源链）→ host 越界判定 → 级联删除。
func TestCollectionLifecycle(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) - skipping", err)
	}
	defer d.Close()
	as := d.Assets()

	suffix := time.Now().UnixNano()
	domain := fmt.Sprintf("coll-%d.example.test", suffix)
	ip := fmt.Sprintf("203.0.%d.%d", (suffix/250)%250, suffix%250+1)
	query := fmt.Sprintf("domain=%q", domain)

	rootID, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	ipID, err := as.UpsertIP(UpsertIPReq{IP: ip, BoundDomains: []string{domain}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = as.DeleteByIDs([]int64{rootID, ipID}) })

	// 建合集：同名（nkey）二次 upsert 应复用同一行。
	cid, err := d.UpsertCollection(query, query, "fofa")
	if err != nil {
		t.Fatal(err)
	}
	cid2, err := d.UpsertCollection("  "+query+"  ", query+"#2", "fofa")
	if err != nil {
		t.Fatal(err)
	}
	if cid != cid2 {
		t.Fatalf("nkey dedup failed: %d != %d", cid, cid2)
	}
	t.Cleanup(func() { _ = d.DeleteCollection(cid) })

	// 加成员：一个不存在的 asset id 应被 JOIN 静默跳过。
	if err := d.AddCollectionMembers(cid, []int64{rootID, ipID, 1 << 40}); err != nil {
		t.Fatal(err)
	}

	cols, err := d.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	var found *Collection
	for i := range cols {
		if cols[i].ID == cid {
			found = &cols[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("collection %d not listed", cid)
	}
	if found.MemberCount != 2 {
		t.Fatalf("member count=%d, want 2", found.MemberCount)
	}

	// 按合集目标创建任务。
	task, err := d.CreateTaskWithOptions("collection target", "goal", TaskCreateOptions{CollectionIDs: []int64{cid}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	if len(task.CollectionIDs) != 1 || task.CollectionIDs[0] != cid {
		t.Fatalf("task.CollectionIDs=%v, want [%d]", task.CollectionIDs, cid)
	}

	scopes, err := as.ListTaskScope(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].Kind != "collection" || scopes[0].CollectionID == nil || *scopes[0].CollectionID != cid {
		t.Fatalf("task scope=%+v, want single collection scope", scopes)
	}

	// task_ids 快照：两个成员资产都应关联到任务。
	var linked int
	if err := d.QueryRow(`SELECT count(*) FROM assets WHERE id=ANY($1) AND $2=ANY(task_ids)`,
		[]int64{rootID, ipID}, task.ID).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 2 {
		t.Fatalf("task_ids snapshot linked=%d, want 2", linked)
	}

	// 越界判定：域内放行、域外拒绝。
	allowed, hasScope, err := as.ScopeAllowsHost(task.ID, domain)
	if err != nil || !hasScope || !allowed {
		t.Fatalf("ScopeAllowsHost(%s)=%v/%v err=%v, want allowed within scope", domain, allowed, hasScope, err)
	}
	allowed, hasScope, err = as.ScopeAllowsHost(task.ID, fmt.Sprintf("out-%d.example.test", suffix))
	if err != nil || !hasScope || allowed {
		t.Fatalf("ScopeAllowsHost(out)=%v/%v err=%v, want rejected out of scope", allowed, hasScope, err)
	}

	// 写回闸门：合集成员应判 own（本任务显式范围），陌生资产判 foreign。
	foreignID, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: fmt.Sprintf("foreign-%d.example.test", suffix)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = as.DeleteByIDs([]int64{foreignID}) })
	own, _, foreign, err := as.ClassifyAssetsForTask(task.ID, []int64{rootID, ipID, foreignID})
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != 2 || len(foreign) != 1 || foreign[0] != foreignID {
		t.Fatalf("ClassifyAssetsForTask own=%v foreign=%v, want own=[%d %d] foreign=[%d]", own, foreign, rootID, ipID, foreignID)
	}

	// 覆盖度分母应包含两个合集成员资产。
	cov, err := as.TaskCoverage(task.ID, task.ExplorationID)
	if err != nil {
		t.Fatal(err)
	}
	if cov.Denominator < 2 {
		t.Fatalf("coverage denominator=%d, want >=2", cov.Denominator)
	}

	// 级联删除：删合集后 task_scope 的 collection 行应一并消失。
	if err := d.DeleteCollection(cid); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := d.QueryRow(`SELECT count(*) FROM task_scope WHERE task_id=$1 AND kind='collection'`, task.ID).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("cascade delete left %d task_scope rows", remaining)
	}
}

// TestCollectionInvalidTaskCreate 校验不存在的合集 id 在创建任务时报错。
func TestCollectionInvalidTaskCreate(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) - skipping", err)
	}
	defer d.Close()

	if _, err := d.CreateTaskWithOptions("bad collection", "goal", TaskCreateOptions{CollectionIDs: []int64{1 << 40}}); err == nil {
		t.Fatal("expected error for non-existent collection id")
	}
	if _, err := d.CreateTaskWithOptions("zero collection", "goal", TaskCreateOptions{CollectionIDs: []int64{0}}); err == nil {
		t.Fatal("expected error for non-positive collection id")
	}
}
