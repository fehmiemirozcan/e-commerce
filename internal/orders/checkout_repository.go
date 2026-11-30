package orders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CartItem, sepetten okunan temel ürün ve miktar bilgisini taşır.
type CartItem struct {
	ProductID int
	Quantity  int
}

// ProductSnapshot, veritabanından kilitlenerek okunan ürün bilgilerini taşır.
type ProductSnapshot struct {
	ID    int
	Price int
	Stock int
	Slug  string
	Name  string
}

// GetCartItemsByCartID, sepetin o anki içeriğini döner.
func GetCartItemsByCartID(ctx context.Context, tx pgx.Tx, cartID int) ([]CartItem, error) {
	query := `SELECT product_id, quantity FROM cart_items WHERE cart_id = $1`

	rows, err := tx.Query(ctx, query, cartID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cartItems []CartItem
	for rows.Next() {
		var item CartItem
		if err := rows.Scan(&item.ProductID, &item.Quantity); err != nil {
			return nil, err
		}
		cartItems = append(cartItems, item)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return cartItems, nil
}

// LockAndGetProducts, ürün satırlarını PostgreSQL seviyesinde kilitler (Pessimistic Lock) ve güncel ürün listesini döner.
func LockAndGetProducts(ctx context.Context, tx pgx.Tx, productIDs []int, locale string) (map[int]ProductSnapshot, error) {
	query := `
		SELECT 
			p.id, 
			p.price, 
			p.stock, 
			p.slug, 
			COALESCE(pt.name, p.slug) AS name
		FROM products p
		LEFT JOIN product_translations pt ON p.id = pt.product_id AND pt.locale = $2
		WHERE p.id = ANY($1) AND p.status = 'active'
		FOR UPDATE
	`

	rows, err := tx.Query(ctx, query, productIDs, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	productMap := make(map[int]ProductSnapshot)
	for rows.Next() {
		var p ProductSnapshot
		if err := rows.Scan(&p.ID, &p.Price, &p.Stock, &p.Slug, &p.Name); err != nil {
			return nil, err
		}
		productMap[p.ID] = p
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return productMap, nil
}

// InsertOrder, orders tablosuna pending_payment durumunda yeni bir sipariş satırı ekler ve oluşturulan order_id'yi döner.
func InsertOrder(ctx context.Context, tx pgx.Tx, userID int, totalAmount int, currency string) (int, error) {
	query := `
		INSERT INTO orders (user_id, total_amount, currency, status)
		VALUES ($1, $2, $3, 'pending_payment')
		RETURNING id
	`
	var orderID int
	err := tx.QueryRow(ctx, query, userID, totalAmount, currency).Scan(&orderID)
	return orderID, err
}

// InsertOrderItems, sipariş anındaki ürün adı, adet ve birim fiyatı snapshot olarak order_items tablosuna ekler.
func InsertOrderItems(ctx context.Context, tx pgx.Tx, orderID int, items []OrderItem) error {
	query := `
		INSERT INTO order_items (order_id, product_id, product_name, quantity, unit_price, total_price)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	for _, item := range items {
		_, err := tx.Exec(ctx, query, orderID, item.ProductID, item.ProductName, item.Quantity, item.UnitPrice, item.TotalPrice)
		if err != nil {
			return err
		}
	}
	return nil
}

// InsertPayment, payments tablosuna bank_transfer, awaiting_transfer ve reference_code ile kayıt açar.
func InsertPayment(ctx context.Context, tx pgx.Tx, orderID int, userID int, amount int, currency string, referenceCode string) error {
	query := `
		INSERT INTO payments (order_id, user_id, method, amount, currency, reference_code, status)
		VALUES ($1, $2, 'bank_transfer', $3, $4, $5, 'awaiting_transfer')
	`
	_, err := tx.Exec(ctx, query, orderID, userID, amount, currency, referenceCode)
	return err
}

// DeductProductStock, belirtilen ürünün stoğunu düşürür.
func DeductProductStock(ctx context.Context, tx pgx.Tx, productID int, quantity int) error {
	query := `
		UPDATE products 
		SET stock = stock - $1, updated_at = CURRENT_TIMESTAMP 
		WHERE id = $2 AND stock >= $1
	`
	res, err := tx.Exec(ctx, query, quantity, productID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return errors.New("insufficient stock or product not found")
	}
	return nil
}

// ClearCart, sipariş tamamlandığı için sepet satırlarını siler.
func ClearCart(ctx context.Context, tx pgx.Tx, cartID int) error {
	query := `DELETE FROM cart_items WHERE cart_id = $1`
	_, err := tx.Exec(ctx, query, cartID)
	return err
}

// ExecuteCheckoutTransaction, transaction başlatıp yukarıdaki alt fonksiyonları sırasıyla çalıştırır.
// Herhangi bir hata durumunda ROLLBACK yapar, hepsi başarılıysa COMMIT edip CheckoutResponse ve etkilenen ürün slug'larını döner.
func ExecuteCheckoutTransaction(ctx context.Context, pool *pgxpool.Pool, userID int, cartID int, locale string) (*CheckoutResponse, []string, error) {
	// 1. Transaction başlat
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	// Hata çıkarsa otomatik geri al (Rollback)
	defer tx.Rollback(ctx)

	// 2. Sepet kalemlerini oku
	cartItems, err := GetCartItemsByCartID(ctx, tx, cartID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get cart items: %w", err)
	}
	if len(cartItems) == 0 {
		return nil, nil, errors.New("cart is empty")
	}

	// 3. Kilitlenecek ürün ID'lerini topla
	productIDs := make([]int, len(cartItems))
	for i, item := range cartItems {
		productIDs[i] = item.ProductID
	}

	// 4. Ürünleri PostgreSQL'de satır seviyesinde kilitle (FOR UPDATE)
	productMap, err := LockAndGetProducts(ctx, tx, productIDs, locale)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to lock products: %w", err)
	}

	// 5. Stok doğrulaması yap, toplam tutarı hesapla ve snapshot kalemlerini hazırla
	var totalAmount int
	var orderItems []OrderItem
	var purchasedSlugs []string

	for _, item := range cartItems {
		product, exists := productMap[item.ProductID]
		if !exists {
			return nil, nil, fmt.Errorf("product %d is not available or inactive", item.ProductID)
		}

		if product.Stock < item.Quantity {
			return nil, nil, fmt.Errorf("insufficient stock for product: %s", product.Name)
		}

		itemTotalPrice := product.Price * item.Quantity
		totalAmount += itemTotalPrice

		orderItems = append(orderItems, OrderItem{
			ProductID:   product.ID,
			ProductName: product.Name,
			Quantity:    item.Quantity,
			UnitPrice:   product.Price,
			TotalPrice:  itemTotalPrice,
		})

		purchasedSlugs = append(purchasedSlugs, product.Slug)
	}

	// 6. Banka konfigürasyonunu yükle
	var bankCfg BankConfig
	bankCfg.LoadBankConfig()

	currency := bankCfg.BANK_CURRENCY
	if currency == "" {
		currency = "TRY"
	}

	// 7. Sipariş kaydını oluştur (orders tablosu)
	orderID, err := InsertOrder(ctx, tx, userID, totalAmount, currency)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to insert order: %w", err)
	}

	// 8. Snapshot kalemlerini kaydet (order_items tablosu)
	if err := InsertOrderItems(ctx, tx, orderID, orderItems); err != nil {
		return nil, nil, fmt.Errorf("failed to insert order items: %w", err)
	}

	// 9. Benzersiz ödeme referans kodunu üret (ORD-XXXXXX)
	referenceCode, err := GenerateReferenceCode()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to generate reference code: %w", err)
	}

	// 10. Ödeme kaydını oluştur (payments tablosu)
	if err := InsertPayment(ctx, tx, orderID, userID, totalAmount, currency, referenceCode); err != nil {
		return nil, nil, fmt.Errorf("failed to insert payment: %w", err)
	}

	// 11. Satılan ürünlerin stoklarını düşür
	for _, item := range cartItems {
		if err := DeductProductStock(ctx, tx, item.ProductID, item.Quantity); err != nil {
			return nil, nil, fmt.Errorf("failed to deduct stock for product %d: %w", item.ProductID, err)
		}
	}

	// 12. Sepeti temizle
	if err := ClearCart(ctx, tx, cartID); err != nil {
		return nil, nil, fmt.Errorf("failed to clear cart: %w", err)
	}

	// 13. Tüm adımlar başarılıysa Transaction'ı kalıcı olarak onayla (COMMIT)
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("failed to commit checkout transaction: %w", err)
	}

	// 14. Müşteriye gösterilecek yanıtı hazırla
	response := &CheckoutResponse{
		OrderID:     orderID,
		TotalAmount: totalAmount,
		Status:      "pending_payment",
		Currency:    currency,
		Payment: BankInfoResponse{
			BankName:      bankCfg.BANK_NAME,
			AccountHolder: bankCfg.BANK_ACCOUNT_NAME,
			IBAN:          bankCfg.BANK_IBAN,
			Currency:      currency,
			ReferenceCode: referenceCode,
			Amount:        totalAmount,
		},
		CreatedAt: time.Now(),
	}

	return response, purchasedSlugs, nil
}
