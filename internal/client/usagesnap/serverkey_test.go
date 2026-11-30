package usagesnap

import "testing"

// ServerKey が同じサーバを指す綴りを 1 つの鍵にそろえ、別のサーバ（パスの大文字小文字を含む）を分けること。
func TestServerKeyCanonical(t *testing.T) {
	const base = "https://issues.example.invalid/lt"
	want := ServerKey(base)
	if want == "" {
		t.Fatal("前提が崩れています: 鍵が作れない")
	}
	for _, same := range []string{
		base + "/",
		base + "/api/v1",
		"  " + base + "  ",
		"HTTPS://issues.example.invalid/lt",
		"https://ISSUES.Example.Invalid/lt",
		"https://issues.example.invalid:443/lt",
		"HTTPS://ISSUES.EXAMPLE.INVALID:443/lt/api/v1/",
	} {
		if got := ServerKey(same); got != want {
			t.Errorf("ServerKey(%q) = %q（%q と同じサーバのはず）", same, got, want)
		}
	}
	for _, other := range []string{
		"https://issues.example.invalid/LT",      // パスの大文字小文字は区別する
		"http://issues.example.invalid/lt",       // scheme が違う
		"https://issues.example.invalid:8443/lt", // 既定でないポート
		"https://other.example.invalid/lt",
		"https://issues.example.invalid/lt2",
	} {
		if got := ServerKey(other); got == want {
			t.Errorf("ServerKey(%q) が %q と同じ鍵になった", other, base)
		}
	}
	// http の既定のポートも落とす
	if ServerKey("http://127.0.0.1:80/im") != ServerKey("HTTP://127.0.0.1/im") {
		t.Error("http の :80 と大文字の scheme が同じ鍵にならない")
	}
	if ServerKey("http://127.0.0.1:18090/im") == ServerKey("http://127.0.0.1/im") {
		t.Error("既定でないポートが落ちた")
	}
	if ServerKey("http://[::1]:80/im") != ServerKey("http://[::1]/im") {
		t.Error("IPv6 の literal で既定のポートが落ちない")
	}
	if ServerKey("") != "" || ServerKey("   ") != "" {
		t.Error("URL が無いのに鍵ができた")
	}
}
