CREATE TABLE products (
    sku varchar(32) PRIMARY KEY,
    name text NOT NULL,
    price_cents bigint NOT NULL CHECK (price_cents BETWEEN 1 AND 10000000000),
    stock integer NOT NULL CHECK (stock >= 0)
);

CREATE TABLE orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id text NOT NULL,
    request_key varchar(64) NOT NULL,
    sku varchar(32) NOT NULL REFERENCES products(sku),
    quantity integer NOT NULL CHECK (quantity BETWEEN 1 AND 100),
    unit_price_cents bigint NOT NULL CHECK (unit_price_cents BETWEEN 1 AND 10000000000),
    total_cents bigint GENERATED ALWAYS AS (quantity * unit_price_cents) STORED,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','confirmed','cancelled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, request_key)
);

-- 先按用户定位，再沿着订单号倒序翻页。
CREATE INDEX orders_owner_id_desc ON orders (owner_id, id DESC);
