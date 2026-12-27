// Package cluster reads snapshots through client-go. Only local configuration
// may supply addresses and credentials. The browser selects a context by name.
package cluster

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

type Reader struct {
	Kubeconfig  string
	OnlyContext string
	// LoopbackTarget routes one local kind context over its Docker network.
	// TLS still verifies the original server name.
	LoopbackTarget string
}

type Context struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Current   bool   `json:"current"`
}

func (r Reader) load() (*api.Config, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if r.Kubeconfig != "" {
		rules.ExplicitPath = r.Kubeconfig
	}
	cfg, err := rules.Load()
	if err != nil || len(cfg.Contexts) == 0 {
		return nil, errors.New("Не удалось прочитать kubeconfig. Проверьте путь, права и наличие контекстов на сервере KuSeg.")
	}
	return cfg, nil
}

func (r Reader) Contexts() ([]Context, error) {
	cfg, err := r.load()
	if err != nil {
		return nil, err
	}
	var result []Context
	for name, c := range cfg.Contexts {
		if c == nil || name == "" || r.OnlyContext != "" && name != r.OnlyContext {
			continue
		}
		ns := c.Namespace
		if ns == "" {
			ns = "default"
		}
		result = append(result, Context{name, ns, name == cfg.CurrentContext})
	}
	if len(result) == 0 {
		return nil, errors.New("В kubeconfig нет разрешённого контекста.")
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

type connection struct {
	conf *rest.Config
	http *http.Client
}

func (r Reader) connection(name string) (*connection, error) {
	cfg, err := r.load()
	if err != nil {
		return nil, err
	}
	c := cfg.Contexts[name]
	if name == "" || c == nil || cfg.Clusters[c.Cluster] == nil || r.OnlyContext != "" && name != r.OnlyContext {
		return nil, errors.New("Недоступный контекст Kubernetes.")
	}
	if auth := cfg.AuthInfos[c.AuthInfo]; auth != nil && (auth.Exec != nil || auth.AuthProvider != nil) {
		return nil, errors.New("Плагины входа отключены. Используйте kubeconfig с токеном или клиентским сертификатом.")
	}
	server := cfg.Clusters[c.Cluster]
	addr, err := url.Parse(server.Server)
	if err != nil || addr.Scheme != "https" || addr.Hostname() == "" || addr.User != nil || server.InsecureSkipTLSVerify {
		return nil, errors.New("Нужен адрес HTTPS с проверкой сертификата API.")
	}
	conf, err := clientcmd.NewNonInteractiveClientConfig(*cfg, name, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
	if err != nil {
		return nil, errors.New("Ошибка параметров подключения в kubeconfig.")
	}
	if r.LoopbackTarget != "" {
		host, port, err := net.SplitHostPort(r.LoopbackTarget)
		if r.OnlyContext == "" || err != nil || host == "" || port == "" || !(net.ParseIP(addr.Hostname()).IsLoopback() || strings.EqualFold(addr.Hostname(), "localhost")) {
			return nil, errors.New("Для перенаправления локального API укажите один контекст и адрес host:port.")
		}
		if conf.ServerName == "" {
			conf.ServerName = addr.Hostname()
		}
		addr.Host = r.LoopbackTarget
		conf.Host = addr.String()
		conf.Proxy = http.ProxyURL(nil)
	}
	conf.Timeout = 10 * time.Second
	conf.UserAgent = "KuSeg/0.1"
	httpClient, err := rest.HTTPClientFor(conf)
	if err != nil {
		return nil, errors.New("Не удалось настроить TLS. Проверьте сертификаты в kubeconfig.")
	}
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &connection{conf, httpClient}, nil
}

func (r Reader) client(name string) (dynamic.Interface, error) {
	conn, err := r.connection(name)
	if err != nil {
		return nil, err
	}
	client, err := dynamic.NewForConfigAndClient(conn.conf, conn.http)
	if err != nil {
		return nil, errors.New("Не удалось создать клиент Kubernetes.")
	}
	return client, nil
}
