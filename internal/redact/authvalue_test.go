package redact

import (
	"strings"
	"testing"
)

// madeUpOfTwoMakes are a token in letters of both cases and one in hex digits,
// neither with a head any vendor's rule knows.
var madeUpOfTwoMakes = []string{"Zq8vR2mT6wLpX4nB9sKd3fHj", "9f86d081884c7d659a2feaa0c55ad015"}

// goesMasked fails for each form whose % goes as written, a token in its
// place, as it is and inside a JSON string.
func goesMasked(t *testing.T, secrets, forms []string) {
	t.Helper()
	for _, form := range forms {
		for _, secret := range secrets {
			text := strings.ReplaceAll(form, "%", secret)
			inJSON := `{"text":"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`).Replace(text) + `"}`
			for _, s := range []string{text, inJSON} {
				Forget()
				if out, _ := Mask(s, Options{Secrets: true}); strings.Contains(out, secret) {
					t.Errorf("not masked: %q -> %q", s, out)
				}
			}
		}
	}
	Forget()
}

// goesAsWritten fails for each text a mask takes something from.
func goesAsWritten(t *testing.T, texts []string) {
	t.Helper()
	for _, text := range texts {
		Forget()
		if out, n := Mask(text, Options{Secrets: true}); n != 0 || out != text {
			t.Errorf("masked: %q -> %q", text, out)
		}
	}
	Forget()
}

func TestAuthorizationInCodeMasked(t *testing.T) {
	goesMasked(t, madeUpOfTwoMakes, []string{
		`const r = await fetch(url, { headers: { Authorization: "Bearer %" } });`,
		"headers: { Authorization: `Bearer %` }",
		`headers.set('Authorization', 'Bearer %')`,
		`req.Header.Set("Authorization", "Bearer %")`,
		`'Authorization' => 'Bearer %',`,
		`client.DefaultRequestHeaders["Authorization"] = "Bearer %";`,
		`headers["Authorization"] = "%"`,
		`{Authorization: 'Token %'}`,
		`Authorization=Bearer %`,
		"metadata: authorization=bearer %",
		`http GET https://a.internal/x Authorization:"Bearer %"`,
		"I sent Authorization: Bearer % and got a 401",
		"the header was Bearer %", "the header was Bearer Zq8vR2/%", "Authorization=\"Bearer %==\"",
		"[2026-12-01 10:00:01] auth ok, bearer %, 12 ms",
	})
}

func TestBasicSignInMasked(t *testing.T) {
	goesMasked(t, []string{"Ym9iOmh1bnRlcjIycGFzcw=="}, []string{
		`headers: { Authorization: "Basic %" }`, `h.Set("Authorization", "Basic %")`, "sent Basic % to the proxy",
	})
	goesMasked(t, []string{"hunter22", "Moon@light"}, []string{
		"requests.get(url, auth=('bob', '%'))", `requests.get(url, auth = ("bob", "%"))`, "s.auth=('bob','%')",
		"HTTPBasicAuth('bob', '%')", "HTTPDigestAuth('bob', '%')", `req.SetBasicAuth("bob", "%")`, `httpx.BasicAuth("bob", "%")`,
	})
}

func TestPipedPasswordMasked(t *testing.T) {
	goesMasked(t, []string{"hunter22", "Moon@light", "482913"}, []string{
		"echo % | sudo -S ls", "echo '%' | sudo -S systemctl restart nginx", `echo "%" | sudo -u www -S ls`, "echo % | sudo -kS ls",
		"printf '%' | docker login -u bob --password-stdin", "echo -n '%' | docker login r.internal -u bob --password-stdin",
		"echo 'bob:%' | chpasswd", "echo 'bob:%' | sudo chpasswd", "echo % | passwd --stdin bob",
		"echo '%' | gpg --batch --passphrase-fd 0 -d a.gpg",
	})
}

func TestTokenBeforeAHostMasked(t *testing.T) {
	goesMasked(t, madeUpOfTwoMakes, []string{
		"git clone https://%@git.a.internal/bob/shop.git", "https://%@o1.ingest.a.internal/2", "url = HTTPS://%@git.a.internal/x",
		"pip install git+https://%@git.a.internal/bob/shop",
	})
}

func TestAuthWordsGoAsWritten(t *testing.T) {
	goesAsWritten(t, []string{
		"Send the bearer token in the Authorization header.",
		"Authorization: Bearer <token>", "Authorization: Bearer $TOKEN", "Authorization: Bearer ${{ secrets.DEPLOY_TOKEN_2 }}",
		`headers: { Authorization: "Bearer " + token2 }`, "headers: { Authorization: `Bearer ${config.token2}` }",
		`headers["Authorization"] = "Bearer " + os.environ["TOKEN_V2"]`,
		"bearer authentication/authorization2 is set", "bearer config.auth.accessToken2", "Bearer your-access-token-goes-here",
		"bearer 12345678901234567890", "bearer: Bearer readToken2FromVault9x(ctx)",
		"apiVersion: rbac.authorization.k8s.io/v1beta1", "resource a 'Microsoft.Authorization/roleAssignments/2022-04-01'",
		"grant_type=authorization_code", `authorization = loadAuthorizationFromDisk2(path)`, `h["authorization"] = "AWS4-HMAC-SHA256" + x`,
		"Basic authentication", "basic configuration of it", "Basic YXV0aGVudGljYXRpb24h",
		"requests.get(url, auth=('user', 'password'))", "auth=(user, password2)", `SetBasicAuth("bob", "$PASSWORD2")`, "authenticate('bob', 'in the hall')",
		"echo hello | sudo tee /etc/motd", "echo $PASSWORD | sudo -S ls", `echo "pw-$(cat pw1)" | sudo -S ls`, "echo '{{ vault.pw1 }}' | sudo -S ls", "echo 'pw-{{ pw1 }}' | sudo -S ls", "echo my_passwd1 | sudo -S ls", "echo '<sudo-pw-1>' | sudo -S ls",
		"echo yourpw1 | sudo -S ls", "echo hello22 | sudo ls -s", `echo "$(pass show x)" | docker login --password-stdin`, "echo x | docker login --password-stdin",
		"echo done | sudo sh install.sh", "printf 'Hello' | sha256sum --stdin", "echo hello22 | sort -S 1M",
		"https://bob@git.a.internal/x", "ssh://a-long-user-name-of-2024@host/x", "https://a.internal/@scope/a-package-2024-name@1.2.3",
		"https://some-long-organisation-name@dev.azure.com/x", `"pattern":"^https?://[-a-zA-Z0-9+]{16}@"`,
	})
}
