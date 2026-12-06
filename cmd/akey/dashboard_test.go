package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Lensi-zhang/Akey-CLI/internal/config"
)

func TestBareCommandShowsDashboardWhenProfilesExist(t *testing.T) {
	application, secrets, _ := newTestApplication(t)
	profile := createTestProfile(t, application, "volc")
	if err := application.config.Use(profile.Name); err != nil {
		t.Fatal(err)
	}
	secrets.secrets[profile.ID] = testSecret

	code, stdout, stderr := runTestCommand(application, "", "--no-color")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	for _, want := range []string{"本地密钥管理", "当前环境", "volc", "已配置", "akey helper", "AKEY_NO_DASHBOARD=1"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("面板缺少 %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "初始化向导") {
		t.Fatalf("已有 Profile 时不应进入向导:\n%s", stdout)
	}
	if strings.Contains(stdout, "\x1b[") {
		t.Fatalf("--no-color 输出包含 ANSI 转义:\n%q", stdout)
	}
	if strings.Contains(stdout, testSecret) || strings.Contains(stderr, testSecret) {
		t.Fatal("面板输出了伪密钥")
	}
}

func TestDashboardJSONIncludesCurrentProfile(t *testing.T) {
	application, secrets, _ := newTestApplication(t)
	profile := createTestProfile(t, application, "volc")
	if err := application.config.Use(profile.Name); err != nil {
		t.Fatal(err)
	}
	secrets.secrets[profile.ID] = testSecret

	code, stdout, stderr := runTestCommand(application, "", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("输出不是单个有效 JSON 文档: %v\n%s", err, stdout)
	}
	if view.Current == nil || view.Current.Name != "volc" {
		t.Fatalf("current = %+v", view.Current)
	}
	if !view.Current.KeyConfigured {
		t.Fatalf("current = %+v", view.Current)
	}
	if len(view.Profiles) != 1 || view.Profiles[0].Name != "volc" || !view.Profiles[0].Current {
		t.Fatalf("profiles = %+v", view.Profiles)
	}
	if len(view.Warnings) != 0 {
		t.Fatalf("warnings = %#v", view.Warnings)
	}
	if strings.Contains(stdout, testSecret) {
		t.Fatal("JSON 输出包含伪密钥")
	}
}

func TestDashboardWarnsMissingKeyAndCurrentProfile(t *testing.T) {
	application, _, _ := newTestApplication(t)
	createTestProfile(t, application, "volc")

	code, stdout, stderr := runTestCommand(application, "", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("输出不是单个有效 JSON 文档: %v\n%s", err, stdout)
	}
	if view.Current != nil {
		t.Fatalf("current = %+v", view.Current)
	}
	assertWarningContains(t, view.Warnings, "未设置当前 Profile")
}

func TestDashboardWarnsUnconfiguredKey(t *testing.T) {
	application, _, _ := newTestApplication(t)
	profile := createTestProfile(t, application, "volc")
	if err := application.config.Use(profile.Name); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runTestCommand(application, "", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("输出不是单个有效 JSON 文档: %v\n%s", err, stdout)
	}
	if view.Current == nil || view.Current.KeyConfigured {
		t.Fatalf("current = %+v", view.Current)
	}
	assertWarningContains(t, view.Warnings, "Key 未配置")
}

func TestDashboardListsOtherProfiles(t *testing.T) {
	application, _, _ := newTestApplication(t)
	createTestProfile(t, application, "alpha")
	beta := createTestProfile(t, application, "beta")
	if err := application.config.Use(beta.Name); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runTestCommand(application, "", "--no-color")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "其他 Profile") || !strings.Contains(stdout, "alpha") {
		t.Fatalf("其他 Profile 列表不完整:\n%s", stdout)
	}
	section := stdout
	if index := strings.Index(stdout, "其他 Profile"); index >= 0 {
		section = stdout[index:]
		if end := strings.Index(section, "Agent"); end >= 0 {
			section = section[:end]
		}
	}
	if strings.Contains(section, "beta") {
		t.Fatalf("当前 Profile 不应出现在其他 Profile 列表:\n%s", stdout)
	}

	code, stdout, stderr = runTestCommand(application, "", "--output", "json")
	if code != 0 {
		t.Fatalf("JSON 退出码 = %d, stderr = %s", code, stderr)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, stdout)
	}
	currents := 0
	for _, item := range view.Profiles {
		if item.Current {
			currents++
			if item.Name != "beta" {
				t.Fatalf("current = %+v", item)
			}
		}
	}
	if len(view.Profiles) != 2 || currents != 1 {
		t.Fatalf("profiles = %+v", view.Profiles)
	}
}

func TestDashboardHidesSecretLikeModel(t *testing.T) {
	application, secrets, _ := newTestApplication(t)
	created := createTestProfile(t, application, "leak")
	model := "sk-" + strings.Repeat("a", 32)
	profile, err := application.config.Update(created.Name, config.Patch{Model: &model})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.config.Use(profile.Name); err != nil {
		t.Fatal(err)
	}
	secrets.secrets[profile.ID] = testSecret

	code, stdout, stderr := runTestCommand(application, "", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	if strings.Contains(stdout, model) {
		t.Fatalf("面板回显了疑似密钥:\n%s", stdout)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("输出不是单个有效 JSON 文档: %v\n%s", err, stdout)
	}
	if view.Current == nil || view.Current.Model != "[已隐藏：疑似密钥]" {
		t.Fatalf("current = %+v", view.Current)
	}
	assertWarningContains(t, view.Warnings, "疑似包含密钥")
}

func TestNoDashboardFlagShowsHelp(t *testing.T) {
	application, _, _ := newTestApplication(t)
	createTestProfile(t, application, "volc")

	code, stdout, stderr := runTestCommand(application, "", "--no-dashboard")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	if strings.Contains(stdout, "本地密钥管理") {
		t.Fatalf("--no-dashboard 仍显示面板:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Fatalf("--no-dashboard 未显示帮助:\n%s", stdout)
	}
}

func TestNoDashboardEnvShowsHelp(t *testing.T) {
	t.Setenv("AKEY_NO_DASHBOARD", "1")
	application, _, _ := newTestApplication(t)
	createTestProfile(t, application, "volc")

	code, stdout, stderr := runTestCommand(application, "")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	if strings.Contains(stdout, "本地密钥管理") || !strings.Contains(stdout, "Usage:") {
		t.Fatalf("环境变量跳过行为不符合预期:\n%s", stdout)
	}
}

func TestNoDashboardKeepsJSONOutput(t *testing.T) {
	application, secrets, _ := newTestApplication(t)
	profile := createTestProfile(t, application, "volc")
	if err := application.config.Use(profile.Name); err != nil {
		t.Fatal(err)
	}
	secrets.secrets[profile.ID] = testSecret

	code, stdout, stderr := runTestCommand(application, "", "--no-dashboard", "--output", "json")
	if code != 0 {
		t.Fatalf("退出码 = %d, stderr = %s", code, stderr)
	}
	var view dashboardView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("--output json 仍必须是单个 JSON 文档: %v\n%s", err, stdout)
	}
	if view.Current == nil || view.Current.Name != "volc" {
		t.Fatalf("current = %+v", view.Current)
	}
}

func assertWarningContains(t *testing.T, warnings []string, want string) {
	t.Helper()
	for _, warning := range warnings {
		if strings.Contains(warning, want) {
			return
		}
	}
	t.Fatalf("warnings %#v 不包含 %q", warnings, want)
}
