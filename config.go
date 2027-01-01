package goluu

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config 是框架配置，独立于业务配置。
type Config struct {
	App  AppConfig   `yaml:"app"`
	HTTP *HTTPConfig `yaml:"http"` // 为 nil 时不启动 HTTP server
	NATS *NATSConfig `yaml:"nats"` // 为 nil 时不连接 NATS
	Log  LogConfig   `yaml:"log"`
}

// AppConfig 是应用基础配置。
type AppConfig struct {
	Name            string        `yaml:"name"`
	Env             string        `yaml:"env"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

// HTTPConfig 是内置 HTTP server 配置。
type HTTPConfig struct {
	Addr                  string        `yaml:"addr"`
	ReadTimeout           time.Duration `yaml:"read_timeout"`
	WriteTimeout          time.Duration `yaml:"write_timeout"`
	IdleTimeout           time.Duration `yaml:"idle_timeout"`
	RequestTimeout        time.Duration `yaml:"request_timeout"`
	MaxHeaderBytes        int           `yaml:"max_header_bytes"`
	MaxConcurrentRequests int           `yaml:"max_concurrent_requests"`
}

// NATSConfig 是 NATS 连接与订阅配置。
type NATSConfig struct {
	URL            string        `yaml:"url"`
	Name           string        `yaml:"name"`
	User           string        `yaml:"user"`
	Password       string        `yaml:"password"`
	Token          string        `yaml:"token"`
	CredsFile      string        `yaml:"creds_file"`
	MaxReconnects  int           `yaml:"max_reconnects"` // -1 表示无限重连
	ReconnectWait  time.Duration `yaml:"reconnect_wait"`
	Timeout        time.Duration `yaml:"timeout"`
	HandlerTimeout time.Duration `yaml:"handler_timeout"` // 订阅 handler 执行超时，0 使用默认 30s
	JetStream      bool          `yaml:"jetstream"`
}

// LogConfig 配置日志多路输出。
type LogConfig struct {
	Outputs []LogOutput `yaml:"outputs"`
}

// LogOutput 描述一路日志输出。
// Type 支持 stdout、file、nats；file 需要 file 字段，nats 需要 nats 配置且 subject 可省略（默认 logs.<service>）。
type LogOutput struct {
	Type    string `yaml:"type"`
	Level   string `yaml:"level"`
	File    string `yaml:"file"`
	Subject string `yaml:"subject"`
}

var serviceNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// defaultConfig 返回零配置默认值：service=goluu-app，默认 stdout info 日志，不启用 HTTP/NATS。
func defaultConfig() *Config {
	return &Config{
		App: AppConfig{
			Name:            "goluu-app",
			Env:             "dev",
			ShutdownTimeout: 15 * time.Second,
		},
		Log: LogConfig{
			Outputs: []LogOutput{{Type: "stdout", Level: "info"}},
		},
	}
}

// resolveConfig 按「默认值 → YAML/嵌入配置 → 环境变量 → 显式选项」解析配置。
func resolveConfig(o *options) (*Config, error) {
	if o.config != nil {
		cfg := o.config
		applyConfigOptions(cfg, o)
		cfg.applyDefaults()
		if err := cfg.validate(); err != nil {
			return nil, err
		}
		return cfg, nil
	}

	data, err := readConfigSource(o)
	if err != nil {
		return nil, err
	}

	service := o.serviceName
	if service == "" {
		if v, ok := lookupEnv(o.envPrefix + "APP__NAME"); ok && strings.TrimSpace(v) != "" {
			service = v
		}
	}
	if service == "" {
		service = rawServiceName(data)
	}
	if service == "" {
		service = "goluu-app"
	}

	cfg := defaultConfig()
	if len(data) > 0 {
		expanded, err := expandConfigPlaceholders(data, service)
		if err != nil {
			return nil, fmt.Errorf("goluu: parse config: %w", err)
		}
		if err := decodeStrictYAML(expanded, cfg); err != nil {
			return nil, fmt.Errorf("goluu: decode config: %w", err)
		}
	}

	if err := applyEnvOverrides(cfg, o.envPrefix); err != nil {
		return nil, err
	}
	applyConfigOptions(cfg, o)
	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// applyConfigOptions 应用选项中对配置的显式覆盖。
func applyConfigOptions(cfg *Config, o *options) {
	if o.serviceName != "" {
		cfg.App.Name = o.serviceName
	}
	if o.httpEnabled != nil {
		if *o.httpEnabled {
			if cfg.HTTP == nil {
				cfg.HTTP = &HTTPConfig{}
			}
			if o.httpAddr != "" {
				cfg.HTTP.Addr = o.httpAddr
			}
		} else {
			cfg.HTTP = nil
		}
	}
}

// readConfigSource 读取磁盘或嵌入的 YAML 配置数据。
func readConfigSource(o *options) ([]byte, error) {
	if o.embedConfigFS != nil {
		if o.embedConfigPath == "" {
			return nil, nil
		}
		data, err := o.embedConfigFS.ReadFile(o.embedConfigPath)
		if err != nil {
			return nil, fmt.Errorf("goluu: read embedded config %q: %w", o.embedConfigPath, err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, errors.New("goluu: config file is empty")
		}
		return data, nil
	}
	if o.configPath == "" {
		return nil, nil
	}
	data, err := os.ReadFile(o.configPath)
	if err != nil {
		return nil, fmt.Errorf("goluu: read config file %q: %w", o.configPath, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("goluu: config file is empty")
	}
	return data, nil
}

// lookupEnv 查找环境变量（Windows 不区分大小写，这里尝试原样与大小写变体）。
func lookupEnv(key string) (string, bool) {
	if v, ok := os.LookupEnv(key); ok {
		return v, true
	}
	if v, ok := os.LookupEnv(strings.ToUpper(key)); ok {
		return v, true
	}
	return "", false
}

// rawServiceName 从原始 YAML 中提取 app.name，用于展开 {service} 占位符。
func rawServiceName(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	var raw struct {
		App struct {
			Name string `yaml:"name"`
		} `yaml:"app"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return ""
	}
	return strings.TrimSpace(raw.App.Name)
}

// loadBizConfig 严格解码独立业务配置，并展开 {service} 占位符。
func loadBizConfig(path, service string, target any) error {
	v := reflect.ValueOf(target)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return errors.New("goluu: biz config target must be a non-nil pointer")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("goluu: read biz config %q: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("goluu: biz config %q is empty", path)
	}
	expanded, err := expandConfigPlaceholders(data, service)
	if err != nil {
		return fmt.Errorf("goluu: parse biz config %q: %w", path, err)
	}
	if err := decodeStrictYAML(expanded, target); err != nil {
		return fmt.Errorf("goluu: decode biz config %q: %w", path, err)
	}
	return nil
}

// expandConfigPlaceholders 解析 YAML 节点树，并将字符串值中的 {service} 替换为服务名。
func expandConfigPlaceholders(data []byte, service string) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if root.Kind == 0 {
		return nil, errors.New("config is empty")
	}
	expandNodePlaceholder(&root, service)
	out, err := yaml.Marshal(&root)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// expandNodePlaceholder 递归替换字符串标量中的 {service}。
func expandNodePlaceholder(node *yaml.Node, service string) {
	if node == nil {
		return
	}
	if node.Kind == yaml.ScalarNode {
		if node.Tag == "!!str" {
			node.Value = strings.ReplaceAll(node.Value, "{service}", service)
		}
		return
	}
	for _, child := range node.Content {
		expandNodePlaceholder(child, service)
	}
}

// decodeStrictYAML 使用 KnownFields(true) 严格解码单个 YAML 文档。
func decodeStrictYAML(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("config must contain a single YAML document")
		}
		return err
	}
	return nil
}

var errUnknownEnvKey = errors.New("unknown config key")

// applyEnvOverrides 将前缀环境变量（如 APP_HTTP__ADDR）覆盖到配置结构体。
// 仅支持标量字段；未知的 APP_* 环境变量会被忽略，避免与其他系统变量冲突。
func applyEnvOverrides(cfg *Config, prefix string) error {
	if prefix == "" {
		return nil
	}
	root := reflect.ValueOf(cfg).Elem()
	for _, kv := range os.Environ() {
		key, val, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(key, prefix) {
			continue
		}
		rest := strings.TrimPrefix(key, prefix)
		if rest == "" {
			continue
		}
		parts := strings.Split(strings.ToLower(rest), "__")
		valid := true
		for _, p := range parts {
			if p == "" {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if err := setEnvValue(root, parts, val); err != nil {
			if errors.Is(err, errUnknownEnvKey) {
				continue
			}
			return fmt.Errorf("goluu: env %s: %w", key, err)
		}
	}
	return nil
}

// setEnvValue 按 YAML 字段路径将字符串环境变量写入配置结构体。
func setEnvValue(v reflect.Value, parts []string, raw string) error {
	if len(parts) == 0 {
		return errUnknownEnvKey
	}
	if v.Kind() == reflect.Pointer {
		if v.Type().Elem().Kind() != reflect.Struct {
			return errUnknownEnvKey
		}
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return errUnknownEnvKey
	}

	part := parts[0]
	var field reflect.Value
	for i := 0; i < v.NumField(); i++ {
		sf := v.Type().Field(i)
		tag := strings.Split(sf.Tag.Get("yaml"), ",")[0]
		if tag == part {
			field = v.Field(i)
			break
		}
	}
	if !field.IsValid() || !field.CanSet() {
		return errUnknownEnvKey
	}

	if len(parts) > 1 {
		return setEnvValue(field, parts[1:], raw)
	}
	return assignEnvScalar(field, raw)
}

// assignEnvScalar 将字符串解析为字段对应的标量类型。
func assignEnvScalar(field reflect.Value, raw string) error {
	if field.Kind() == reflect.Pointer {
		if field.Type().Elem() == reflect.TypeOf(time.Duration(0)) {
			d, err := time.ParseDuration(raw)
			if err != nil {
				return fmt.Errorf("invalid duration %q: %w", raw, err)
			}
			v := reflect.New(field.Type().Elem())
			v.Elem().SetInt(int64(d))
			field.Set(v)
			return nil
		}
		return errUnknownEnvKey
	}

	switch field.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("invalid bool %q: %w", raw, err)
		}
		field.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if field.Type() == reflect.TypeOf(time.Duration(0)) {
			d, err := time.ParseDuration(raw)
			if err != nil {
				return fmt.Errorf("invalid duration %q: %w", raw, err)
			}
			field.SetInt(int64(d))
			return nil
		}
		n, err := strconv.ParseInt(raw, 10, field.Type().Bits())
		if err != nil {
			return fmt.Errorf("invalid integer %q: %w", raw, err)
		}
		field.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(raw, 10, field.Type().Bits())
		if err != nil {
			return fmt.Errorf("invalid unsigned integer %q: %w", raw, err)
		}
		field.SetUint(n)
	default:
		return errUnknownEnvKey
	}
	return nil
}

// applyDefaults 为已启用的配置段填充默认值。
func (c *Config) applyDefaults() {
	if c.App.Name == "" {
		c.App.Name = "goluu-app"
	}
	if c.App.Env == "" {
		c.App.Env = "dev"
	}
	if c.App.ShutdownTimeout == 0 {
		c.App.ShutdownTimeout = 15 * time.Second
	}
	if c.HTTP != nil {
		h := c.HTTP
		if h.Addr == "" {
			h.Addr = ":8080"
		}
		if h.ReadTimeout == 0 {
			h.ReadTimeout = 10 * time.Second
		}
		if h.WriteTimeout == 0 {
			h.WriteTimeout = 15 * time.Second
		}
		if h.IdleTimeout == 0 {
			h.IdleTimeout = 60 * time.Second
		}
		if h.RequestTimeout == 0 {
			h.RequestTimeout = 30 * time.Second
		}
		if h.MaxHeaderBytes == 0 {
			h.MaxHeaderBytes = 1 << 20
		}
	}
	if c.NATS != nil {
		n := c.NATS
		if n.URL == "" {
			n.URL = "nats://127.0.0.1:4222"
		}
		if n.Timeout == 0 {
			n.Timeout = 5 * time.Second
		}
		if n.ReconnectWait == 0 {
			n.ReconnectWait = 2 * time.Second
		}
		if n.MaxReconnects == 0 {
			n.MaxReconnects = -1
		}
		if n.HandlerTimeout == 0 {
			n.HandlerTimeout = 30 * time.Second
		}
	}
	if len(c.Log.Outputs) == 0 {
		c.Log.Outputs = []LogOutput{{Type: "stdout", Level: "info"}}
	}
	for i := range c.Log.Outputs {
		if strings.TrimSpace(c.Log.Outputs[i].Level) == "" {
			c.Log.Outputs[i].Level = "info"
		}
		if c.Log.Outputs[i].Type == "nats" && c.Log.Outputs[i].Subject == "" {
			c.Log.Outputs[i].Subject = "logs." + c.App.Name
		}
	}
}

// validate 校验配置合法性。
func (c *Config) validate() error {
	if !serviceNamePattern.MatchString(c.App.Name) {
		return fmt.Errorf("goluu: config.app.name %q must start with an alphanumeric character and contain only letters, digits, '.', '_' or '-'", c.App.Name)
	}
	if c.App.ShutdownTimeout <= 0 {
		return errors.New("goluu: config.app.shutdown_timeout must be > 0")
	}
	if c.HTTP != nil {
		h := c.HTTP
		if strings.TrimSpace(h.Addr) == "" {
			return errors.New("goluu: config.http.addr must not be empty")
		}
		if h.ReadTimeout < 0 || h.WriteTimeout < 0 || h.IdleTimeout < 0 {
			return errors.New("goluu: config.http timeouts must be >= 0")
		}
		if h.RequestTimeout <= 0 {
			return errors.New("goluu: config.http.request_timeout must be > 0")
		}
		if h.MaxHeaderBytes < 0 {
			return errors.New("goluu: config.http.max_header_bytes must be >= 0")
		}
		if h.MaxConcurrentRequests < 0 {
			return errors.New("goluu: config.http.max_concurrent_requests must be >= 0")
		}
	}
	if c.NATS != nil {
		n := c.NATS
		if strings.TrimSpace(n.URL) == "" {
			return errors.New("goluu: config.nats.url must not be empty")
		}
		if n.Timeout <= 0 {
			return errors.New("goluu: config.nats.timeout must be > 0")
		}
		if n.ReconnectWait <= 0 {
			return errors.New("goluu: config.nats.reconnect_wait must be > 0")
		}
		if n.MaxReconnects < -1 {
			return errors.New("goluu: config.nats.max_reconnects must be -1 or >= 0")
		}
		if n.HandlerTimeout < 0 {
			return errors.New("goluu: config.nats.handler_timeout must be >= 0")
		}
	}
	for i, out := range c.Log.Outputs {
		if _, err := parseLogLevel(out.Level); err != nil {
			return fmt.Errorf("goluu: config.log.outputs[%d].level: %w", i, err)
		}
		switch out.Type {
		case "stdout":
		case "file":
			if strings.TrimSpace(out.File) == "" {
				return fmt.Errorf("goluu: config.log.outputs[%d].file is required for a file output", i)
			}
		case "nats":
			if strings.TrimSpace(out.Subject) == "" {
				return fmt.Errorf("goluu: config.log.outputs[%d].subject is required for a nats output", i)
			}
			if c.NATS == nil {
				return fmt.Errorf("goluu: config.log.outputs[%d] uses nats but no nats section is configured", i)
			}
		default:
			return fmt.Errorf("goluu: config.log.outputs[%d].type %q is not supported (want stdout, file or nats)", i, out.Type)
		}
	}
	return nil
}

// loadConfigFromFS 是兼容内部调用的嵌入配置加载辅助（当前由 resolveConfig 直接读取）。
func loadConfigFromFS(fs embed.FS, path, envPrefix string) (*Config, error) {
	o := defaultOptions()
	o.envPrefix = envPrefix
	o.embedConfigFS = &fs
	o.embedConfigPath = path
	return resolveConfig(o)
}
