package config

import "testing"

func TestLoadEnablesBankingWithOnlyProviderAndContactSettings(t *testing.T) {
	withConfigTestEnv(t, map[string]string{
		"ENABLE_BANKING_APPLICATION_ID":   "app-id",
		"ENABLE_BANKING_PRIVATE_KEY_PATH": "/run/secrets/enable-banking.pem",
		"ENABLE_BANKING_CALLBACK_URL":     "https://dashboard.example/api/banking/callback",
		"DATA_PROTECTION_EMAIL":           "privacy@example.com",
	}, true, func() {
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if !cfg.EnableBankingEnabled() {
			t.Fatal("EnableBankingEnabled() = false, want true")
		}
	})
}
