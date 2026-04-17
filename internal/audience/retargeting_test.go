package audience

import (
	"testing"
	"time"
)

func TestMergeAndRank(t *testing.T) {
	now := time.Now()
	products := []ScoredProduct{
		{ProductID: "A", Score: 0.5, EventType: "view", LastEvent: now.Add(-1 * time.Hour)},
		{ProductID: "B", Score: 0.9, EventType: "add_to_cart", LastEvent: now.Add(-30 * time.Minute)},
		{ProductID: "A", Score: 0.7, EventType: "add_to_cart", LastEvent: now.Add(-2 * time.Hour)}, // 重复
		{ProductID: "C", Score: 0.3, EventType: "view", LastEvent: now.Add(-5 * time.Hour)},
	}

	result := MergeAndRank(products, 2)
	if len(result) != 2 {
		t.Fatalf("expected 2, got %d", len(result))
	}
	if result[0].ProductID != "B" {
		t.Errorf("first product should be B (score 0.9), got %s", result[0].ProductID)
	}
	// A 合并后应保留 0.7
	if result[1].ProductID != "A" {
		t.Errorf("second product should be A, got %s", result[1].ProductID)
	}
	if result[1].Score != 0.7 {
		t.Errorf("A score should be 0.7 (max dedup), got %v", result[1].Score)
	}
}

func TestMergeAndRank_NoLimit(t *testing.T) {
	products := []ScoredProduct{
		{ProductID: "X", Score: 0.1},
		{ProductID: "Y", Score: 0.2},
	}
	result := MergeAndRank(products, 0)
	if len(result) != 2 {
		t.Errorf("no limit: expected 2, got %d", len(result))
	}
}

func TestMergeAndRank_Empty(t *testing.T) {
	result := MergeAndRank(nil, 5)
	if len(result) != 0 {
		t.Errorf("expected 0, got %d", len(result))
	}
}

func TestLookbackWindow_WeightForAge(t *testing.T) {
	w := LookbackWindow{Days: 30, RecencyWeight: 1.0}

	// 刚发生的事件权重接近 1.0
	weight := w.WeightForAge(0)
	if weight != 1.0 {
		t.Errorf("age=0 weight = %v, want 1.0", weight)
	}

	// 15 天前的事件权重接近 0.5
	weight15 := w.WeightForAge(15 * 24 * time.Hour)
	if weight15 < 0.49 || weight15 > 0.51 {
		t.Errorf("age=15d weight = %v, want ~0.5", weight15)
	}

	// 超过窗口的事件权重为 0
	weight31 := w.WeightForAge(31 * 24 * time.Hour)
	if weight31 != 0 {
		t.Errorf("age>window weight = %v, want 0", weight31)
	}
}

func TestLookbackWindow_Since(t *testing.T) {
	w := LookbackWindow{Days: 7}
	since := w.Since()
	expected := time.Now().UTC().AddDate(0, 0, -7)
	diff := expected.Sub(since)
	if diff < -time.Second || diff > time.Second {
		t.Errorf("Since() = %v, expected ~%v", since, expected)
	}
}
