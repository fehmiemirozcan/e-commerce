package orders

import "time"

// Order yapısı, veritabanındaki sipariş satırını temsil eder.
type Order struct {
	ID          int       `json:"id"`
	UserID      int       `json:"user_id"`
	TotalAmount int       `json:"total_amount"` // Kuruş bazında
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type OrderItem struct {
	ID          int    `json:"id"`
	OrderID     int    `json:"order_id"`
	ProductID   int    `json:"product_id"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int    `json:"unit_price"`
	TotalPrice  int    `json:"total_price"`
	ProductName string `json:"product_name"`
}

type BankInfoResponse struct {
	BankName      string `json:"bank_name"`
	AccountHolder string `json:"account_holder"`
	IBAN          string `json:"iban"`
	Currency      string `json:"currency"`
	ReferenceCode string `json:"reference_code"`
	Amount        int    `json:"amount"`
}

type CheckoutResponse struct {
	OrderID     int              `json:"order_id"`
	TotalAmount int              `json:"total_amount"`
	Status      string           `json:"status"`
	Currency    string           `json:"currency"`
	Payment     BankInfoResponse `json:"payment_info"`
	CreatedAt   time.Time        `json:"created_at"`
}
