// Package protocoldocs 描述本站对外暴露的入站对接协议，
// 供用户中心「API 文档」弹窗按协议渲染。
//
// 目前有两种协议：
//   - dujiao-next：/api/v1/upstream/*，JSON + HMAC-SHA256 签名头
//   - acg-faka：/shared/*，表单 + MD5 签名，见 acg 包
//
// 两种协议的文档结构一致，前端据此统一渲染，不需要按协议分支布局。
package protocoldocs

// Endpoint 描述一个入站接口。
// Key 供前端选择多语言文案；Params 只列业务参数，
// 公共参数（dujiao-next 的签名头、acg-faka 的 app_id/sign）单独在 Sign 中说明。
type Endpoint struct {
	Method   string   `json:"method"`
	Path     string   `json:"path"`
	Key      string   `json:"key"`
	Params   []string `json:"params"`
	Response string   `json:"response"`
	Legacy   bool     `json:"legacy,omitempty"`
}

// Sign 描述请求签名规则。
// Headers 仅 HMAC 类协议使用；Template 是待签名字符串的拼装格式。
type Sign struct {
	Algorithm string   `json:"algorithm"`
	Headers   []string `json:"headers,omitempty"`
	Params    []string `json:"params"`
	Template  string   `json:"template,omitempty"`
}

// Protocol 描述一种入站对接协议。
type Protocol struct {
	Protocol    string     `json:"protocol"`
	BasePath    string     `json:"base_path"`
	Method      string     `json:"method"`
	ContentType string     `json:"content_type"`
	Callback    string     `json:"callback,omitempty"`
	Sign        Sign       `json:"sign"`
	Endpoints   []Endpoint `json:"endpoints"`
}
