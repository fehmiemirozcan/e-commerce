package orders

import (
	"crypto/rand"
	"math/big"
	"os"
)

type BankConfig struct {
	BANK_NAME         string `json:"bank_name"`
	BANK_ACCOUNT_NAME string `json:"account_holder"`
	BANK_IBAN         string `json:"iban"`
	BANK_CURRENCY     string `json:"currency"`
}

func (b *BankConfig) LoadBankConfig() {
	b.BANK_NAME = os.Getenv("BANK_NAME")
	b.BANK_ACCOUNT_NAME = os.Getenv("BANK_ACCOUNT_NAME")
	b.BANK_IBAN = os.Getenv("BANK_IBAN")
	b.BANK_CURRENCY = os.Getenv("BANK_CURRENCY")
}

const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func GenerateReferenceCode() (string, error) {

	result := make([]byte, 6)
	length := big.NewInt(int64(len(charset)))

	for i := 0; i < 6; i++ {
		nums, randError := rand.Int(rand.Reader, length)
		if randError != nil {
			return "", randError
		}
		result[i] = charset[nums.Int64()]
	}
	return "ORD-" + string(result), nil
}
