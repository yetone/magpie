package redact

import "testing"

func TestSecretKeysByWhatTheyDoMasked(t *testing.T) {
	goesMasked(t, madeUpOfTwoMakes, []string{
		"encryption_key: %", `"encryptionKey": "%"`, "encryptionKey: '%',", "master_key=%", "masterKey = \"%\"", "MASTER-KEY: %",
		"signing_key: %", "signing-key: %", "signingKey=%", "license_key=%", "licenseKey: %", "deploy_key: %", "hmac_key=%", "jwt_key: %", "jwtKey: '%'",
		"admin_key: %", "service_key=%", "service_role_key: %", "serviceRoleKey: '%'", "storage_key=%", "storageKey: %", "account_key=%",
		"Ocp-Apim-Subscription-Key: %", "subscription-key=%", "x-functions-key: %", "X-Master-Key: %", "app_key=%", "appKey: '%'",
		"db.encryption_key=%", "routing_key = \"%\"", "webhook_key: %", "dbEncKey: '%'",
	})
}

func TestWrappedLiteralsMasked(t *testing.T) {
	goesMasked(t, madeUpOfTwoMakes, []string{
		"SECRET_KEY = b'%'", `app.secret_key = b"%"`, "aes_key=b'%'", `var jwtKey = []byte("%")`, "jwtSecret := []byte(`%`)",
		"const key = Buffer.from('%', 'hex')", "token: SecretStr('%')", `{"key": b"%"}`,
	})
	goesMasked(t, []string{`\x8f\x12\xa9\x00\xfe\x31`}, []string{"app.secret_key = b'%'"})
	goesMasked(t, []string{"Zq8vR2mT6wLpX4nB9sKd3fHjZq8vR2mT6wLpX4nB9sK="}, []string{"APP_KEY=base64:%", `"key": "base64:%"`})
	goesMasked(t, madeUpOfTwoMakes, []string{"AK: %", "SK：%", "ak=%&x=1", `sk = "%"`, `{"ak": "%"}`})
}

func TestKeysOfThingsGoAsWritten(t *testing.T) {
	goesAsWritten(t, []string{
		"sort_key=createdAt2024descending", "cache_key: user-profile-v2-region-eu", "primaryKey: customer_order_id_2024", "foreign_key=order_line_item_id2",
		"partition_key: tenant-2024-region-eu-1", "object_key: uploads/2026/12/report-final2.pdf", "task_key=q1w2e3r4t5y6u7i8o9p0", "design_key: Zq8vR2mT6wLpX4nB9sKd3fHj", "signing_key=prod_2026_signing_key", "app_key=2024.12.01-beta.1+build.5", "storage_key: loadKey2FromVault9x(ctx)",
		"app_key:=base64Encode2(raw1)",
		"master_key: see the wiki page", "signing_key=$SIGNING_KEY_2026", "signingKey: process.env.SIGNING_KEY_2", "encryption_key: <your-encryption-key-1>",
		"storageKey: 'theme-preference-v2'", "app_key: getAppKeyFromVault2(x)", "encryptionKey: config.crypto.key2,", "jwtKey: Uint8Array;",
		"license_key=XXXXXXXXXXXXXXXX", "signing_key: keys/2026/release.pem", "app_key=my-app-key-name-2024",
		"key = b'content-type'", "key = b'helloworldagain'", "key = b'1234567890123456'", `key := []byte("user:profile:2")`, "key=base64:", "task: 1234567890123456", "sk = nn.Conv2d(in_channels2, 64)", "ak=abcdefghijklmnopq",
	})
}
