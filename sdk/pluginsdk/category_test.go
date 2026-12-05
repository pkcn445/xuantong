package pluginsdk

import (
	"strings"
	"testing"
)

func TestCategoryNormalize(t *testing.T) {
	cases := map[string]string{
		"privilege_escalation":   CategoryPrivilegeEscalation,
		"Privilege-Escalation":   CategoryPrivilegeEscalation,
		" privilege escalation ": CategoryPrivilegeEscalation,
		"PrivEsc":                CategoryPrivilegeEscalation,
		"提权":                     CategoryPrivilegeEscalation,
		"权限提升":                   CategoryPrivilegeEscalation,
		"lateral":                CategoryLateralMovement,
		"LATERAL_MOVEMENT":       CategoryLateralMovement,
		"横向移动":                   CategoryLateralMovement,
		"cred":                   CategoryCredentialAccess,
		"credential-access":      CategoryCredentialAccess,
		"凭据获取":                   CategoryCredentialAccess,
		"persist":                CategoryPersistence,
		"持久化":                    CategoryPersistence,
		"pivot":                  CategoryProxy,
		"TUNNEL":                 CategoryProxy,
		"代理":                     CategoryProxy,
		"misc":                   CategoryOther,
		"其他":                     CategoryOther,
	}
	for raw, want := range cases {
		if got := NormalizeCategory(raw); got != want {
			t.Errorf("NormalizeCategory(%q)=%q，期望 %q", raw, got, want)
		}
	}
}

func TestCategoryNormalizeUnknown(t *testing.T) {
	for _, raw := range []string{"", "   ", "unknown", "提权漏洞", "privilege"} {
		if got := NormalizeCategory(raw); got != "" {
			t.Errorf("NormalizeCategory(%q)=%q，期望空串", raw, got)
		}
		if got := CategoryID(raw); got != CategoryOther {
			t.Errorf("CategoryID(%q)=%q，期望 other", raw, got)
		}
	}
}

func TestCategoryCatalogOrder(t *testing.T) {
	got := CategoryIDs()
	want := []string{
		CategoryPrivilegeEscalation,
		CategoryLateralMovement,
		CategoryCredentialAccess,
		CategoryPersistence,
		CategoryProxy,
		CategoryOther,
	}
	if len(got) != len(want) {
		t.Fatalf("分类数=%d，期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个分类=%q，期望 %q", i+1, got[i], want[i])
		}
	}
}

func TestCategoryCatalogLabels(t *testing.T) {
	cases := map[string]string{
		CategoryPrivilegeEscalation: "权限提升",
		CategoryLateralMovement:     "横向移动",
		CategoryCredentialAccess:    "凭据获取",
		CategoryPersistence:         "权限维持",
		CategoryProxy:               "代理",
		CategoryOther:               "其他",
		"unknown":                   "其他",
	}
	for id, want := range cases {
		if got := CategoryLabel(id); got != want {
			t.Errorf("CategoryLabel(%q)=%q，期望 %q", id, got, want)
		}
	}
	for _, c := range Categories() {
		if c.Label == "" || c.English == "" || c.Description == "" {
			t.Errorf("分类 %q 的展示字段不完整：%+v", c.ID, c)
		}
	}
}

func TestCategoryListText(t *testing.T) {
	text := CategoryListText()
	for _, id := range CategoryIDs() {
		if !strings.Contains(text, id) {
			t.Errorf("分类清单缺少 %q：%s", id, text)
		}
	}
}
