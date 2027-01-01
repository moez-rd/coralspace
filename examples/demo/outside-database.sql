-- The demo's database outside the platform: a small shop. An ingestion signs in as shop_reader, who may only read.
CREATE ROLE shop_reader LOGIN PASSWORD 'shop-reader-secret' IN ROLE pg_read_all_data;

CREATE TABLE customers (
    id int PRIMARY KEY,
    name text NOT NULL,
    city text NOT NULL,
    joined_on date NOT NULL
);
INSERT INTO customers
SELECT n, 'Customer ' || n, (ARRAY['Jakarta', 'Bandung', 'Surabaya', 'Medan', 'Makassar'])[1 + n % 5], date '2026-01-01' + n
FROM generate_series(1, 100) n;

CREATE TABLE products (
    id int PRIMARY KEY,
    name text NOT NULL,
    price numeric(10, 2) NOT NULL
);
INSERT INTO products VALUES
    (1, 'Coffee', 4.50), (2, 'Tea', 3.25), (3, 'Rice', 12.00), (4, 'Sugar', 2.75), (5, 'Salt', 0.90),
    (6, 'Noodles', 1.60), (7, 'Chili sauce', 3.80), (8, 'Coconut milk', 2.20);

CREATE TABLE orders (
    id int PRIMARY KEY,
    customer_id int NOT NULL REFERENCES customers,
    status text NOT NULL,
    ordered_at timestamptz NOT NULL
);
INSERT INTO orders
SELECT n, 1 + n * 7 % 100, (ARRAY['paid', 'paid', 'shipped', 'cancelled'])[1 + n % 4], timestamptz '2026-06-01 08:00:00+07' + n * interval '5 hours'
FROM generate_series(1, 1000) n;

CREATE TABLE order_items (
    order_id int REFERENCES orders,
    product_id int REFERENCES products,
    quantity int NOT NULL,
    PRIMARY KEY (order_id, product_id)
);
-- Three products in each order.
INSERT INTO order_items
SELECT o, 1 + (o + i * 3) % 8, 1 + (o + i) % 5
FROM generate_series(1, 1000) o, generate_series(0, 2) i;
