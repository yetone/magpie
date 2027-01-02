package redact

import (
	"strings"
	"testing"
)

const aPhone = "13800138000"

func TestPhoneUnderAPersonsFieldMasked(t *testing.T) {
	var texts []string
	for _, name := range []string{"username", "user_name", "userName", "account", "login", "loginName", "nickname", "wechat", "wechat_id", "weixin", "alipay",
		"receiver", "recipient", "consignee", "customer", "customerName", "owner", "user", "name", "to", "from", "sender", "caller", "text", "content", "query", "keyword"} {
		texts = append(texts, `"`+name+`": "%"`, name+"=%", name+": %", "<"+name+">%</"+name+">")
	}
	for _, name := range []string{"用户名", "账号", "帐号", "登录账号", "微信", "微信号", "我的微信号", "微信同号", "支付宝", "收件人", "客户", "客服", "号码", "姓名", "备注",
		"张三", "欧阳娜娜", "小王", "王总", "李经理", "房东"} {
		texts = append(texts, name+"：%", name+": %", `"`+name+`": "%"`)
	}
	texts = append(texts, "登录账号：%", "SELECT * FROM users WHERE username = '%'", "https://a.internal/login?username=%",
		`{"name":"phone","value":"%"}`, `{"key":"mobile","value":"%"}`, `{"label":"手机号","value":"%"}`, `{"phone":{"value":"%"}}`, "- name: phone\n  value: %")
	for _, text := range texts {
		Forget()
		text = strings.ReplaceAll(text, "%", aPhone)
		if out, _ := Mask(text, Options{Personal: true}); strings.Contains(out, aPhone) {
			t.Errorf("not masked: %q", text)
		}
	}
	Forget()
}

func TestNumberUnderAnotherFieldLeft(t *testing.T) {
	for _, text := range []string{
		"user_id=%", "userId: %", "account_id=%", "accountBalance: %", "user_count=%", "customer_no: %", "file_name=%", "value: %", `{"name":"bytes","value":"%"}`,
		`{"phone":"none"},{"name":"bytes","value":"%"}`, "total: %", "size=%", "offset: %", "fromOffset=%", "token=%",
		"订单号码：%", "客户编号：%", "订单号: %", "用户数：%", "金额：%", "余额: %", "单价：%", "时间：%", "高度：%", "成本：%", "包大小：%", "方差：%", "流水号：%", "总数：%", "任务：%",
		"用户: % 个", "content: % bytes",
	} {
		Forget()
		text = strings.ReplaceAll(text, "%", aPhone)
		if out, _ := Mask(text, Options{Personal: true}); out != text {
			t.Errorf("masked: %q -> %q", text, out)
		}
	}
	Forget()
}
