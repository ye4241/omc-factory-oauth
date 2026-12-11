package main

import (
	"strings"
	"testing"
	"time"
)

func TestQuotaUsesFixedPeriodsForNativeLocalization(t *testing.T) {
	q, err := normalizeQuota(allLimits(10, 20, time.Now().Add(time.Hour).UnixMilli()))
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range q.Groups {
		for i, bucket := range group.Buckets {
			if bucket.Window != []string{"5h", "7d", "30d"}[i] {
				t.Fatalf("unrecognized native period: %s", bucket.Window)
			}
		}
	}
	if len(q.Summary) != 2 || q.Summary[0].Label != "Extra Usage" || q.Summary[0].Format != "currency" {
		t.Fatalf("summary is not concise: %+v", q.Summary)
	}
	if q.Summary[1].Key != "extra_allowed" || q.Summary[1].Label != "Extra Usage Enabled" || q.Summary[1].Value != 1 {
		t.Fatalf("upstream Extra Usage switch is missing: %+v", q.Summary)
	}
	for _, metric := range q.Summary {
		if strings.ContainsAny(metric.Label, "（）()") {
			t.Fatal("implementation note leaked into summary")
		}
	}
}
