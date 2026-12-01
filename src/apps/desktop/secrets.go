package main

// SecretsStatus tells the environment editor whether secrets can be saved.
type SecretsStatus struct {
	// Available: the OS keyring holds (or can hold) the encryption key.
	Available bool `json:"available"`
}

// keyStatus is what the secrets service needs of secrets.Vault.
type keyStatus interface{ Available() bool }

// SecretsService reports on the encryption of secret values.
type SecretsService struct {
	vault keyStatus
}

func NewSecretsService(v keyStatus) *SecretsService { return &SecretsService{vault: v} }

// GetSecretsStatus says whether the OS keyring can be used. Without it,
// secret values cannot be saved: they are never stored in clear.
func (s *SecretsService) GetSecretsStatus() SecretsStatus {
	return SecretsStatus{Available: s.vault.Available()}
}
