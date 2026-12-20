package sys

import "testing"

const sampleT = `nginx: the configuration file /etc/nginx/nginx.conf syntax is ok
# configuration file /etc/nginx/nginx.conf:
http {
    upstream shopapi { server 127.0.0.1:8000; }
    include /etc/nginx/sites-enabled/*;
}
# configuration file /etc/nginx/sites-enabled/bot.conf:
server {
    listen 443 ssl;
    server_name bot.lopez.dev;
    ssl_certificate /nonexistent/fullchain.pem;
    location /webhook {
        proxy_pass http://127.0.0.1:8080/webhook; # trailing comment
    }
    location / { return 404; }
}
server {
    listen 80;
    server_name bot.lopez.dev;
    return 301 https://$host$request_uri;
}
# configuration file /etc/nginx/sites-enabled/api.conf:
server {
    listen 443 ssl;
    server_name api.shop.ua "www.api.shop.ua";
    location / { proxy_pass http://shopapi; }
}
server { listen 80 default_server; server_name _; return 444; }
`

func TestParseNginx(t *testing.T) {
	tree := parseNginx(sampleT)
	var servers []*directive
	var walk func([]*directive)
	walk = func(ds []*directive) {
		for _, d := range ds {
			if d.name == "server" && d.children != nil {
				servers = append(servers, d)
				continue
			}
			walk(d.children)
		}
	}
	walk(tree)
	if len(servers) != 4 {
		t.Fatalf("want 4 server blocks, got %d", len(servers))
	}
	if servers[0].file != "/etc/nginx/sites-enabled/bot.conf" {
		t.Fatalf("file tracking: %q", servers[0].file)
	}
	ups := resolveUpstream("http://shopapi", map[string][]string{"shopapi": {"127.0.0.1:8000"}}, map[int]Listener{8000: {Port: 8000, Unit: "shop-api.service", PID: 5}})
	if len(ups) != 1 || !ups[0].Listening || ups[0].Unit != "shop-api.service" {
		t.Fatalf("upstream resolution: %+v", ups)
	}
	u2 := resolveUpstream("http://127.0.0.1:5000", nil, map[int]Listener{})
	if u2[0].Listening || !u2[0].Local {
		t.Fatalf("broken upstream: %+v", u2)
	}
}

func TestParseHexAddr(t *testing.T) {
	ip, port := parseHexAddr("0100007F:1F90")
	if ip.String() != "127.0.0.1" || port != 8080 {
		t.Fatalf("got %v %d", ip, port)
	}
}
