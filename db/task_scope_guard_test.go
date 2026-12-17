package db

import "testing"

func hasInt64(ids []int64, x int64) bool {
	for _, id := range ids {
		if id == x {
			return true
		}
	}
	return false
}

// 分类修正回归：本任务隔离区里的资产（自己探测/登记的范围外跳板，如同 IP 旁站、
// 上游 IDC 机器）写回时应判 own，不能误判 foreign 卡死写回；别的任务资产仍判 foreign。
func TestClassifyQuarantinedAssetAsOwn(t *testing.T) {
	d := openTestDB(t)
	task, err := d.CreateTask("scope-guard-own", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	other, err := d.CreateTask("scope-guard-other", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(other.ID) })

	as := d.Assets()
	if _, err := as.RegisterTaskAssetScopes(task.ID, []ScopeInput{{Kind: "domain", Value: "approved-scope-guard.example"}}); err != nil {
		t.Fatal(err)
	}

	// 本任务自己探测的范围外资产：全局登记 + 隔离区（与 insert_assets 越界路径一致）。
	pivot, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: "pivot-scope-guard.example", TaskID: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := as.AddAssetQuarantine(task.ID, pivot, "insert_assets", "outside scope"); err != nil {
		t.Fatal(err)
	}

	// 别的任务登记的资产：对本任务应是 foreign。
	foreignAsset, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: "foreign-scope-guard.example", TaskID: other.ID})
	if err != nil {
		t.Fatal(err)
	}

	own, source, foreign, err := as.ClassifyAssetsForTask(task.ID, []int64{pivot, foreignAsset})
	if err != nil {
		t.Fatal(err)
	}
	if !hasInt64(own, pivot) {
		t.Fatalf("隔离区资产应判 own：own=%v source=%v foreign=%v", own, source, foreign)
	}
	if !hasInt64(foreign, foreignAsset) {
		t.Fatalf("别的任务资产应判 foreign：own=%v source=%v foreign=%v", own, source, foreign)
	}

	// 自己隔离过的资产不算 foreign，允许重复插入/更新。
	if fid, owners, err := as.FindForeignAssetForTask(task.ID, []string{"pivot-scope-guard.example"}, nil, nil); err != nil || fid != 0 {
		t.Fatalf("本任务隔离过的资产不应判 foreign：id=%d owners=%q err=%v", fid, owners, err)
	}
	// 别的任务资产仍应判 foreign。
	if fid, _, err := as.FindForeignAssetForTask(task.ID, []string{"foreign-scope-guard.example"}, nil, nil); err != nil || fid == 0 {
		t.Fatalf("别的任务资产应判 foreign：id=%d err=%v", fid, err)
	}
}
