// Pages 只读写本地演示库。场次按北京时间切换，重复投递使用原订单编号。
export function flashRound(now = Date.now()) {
  return new Date(now + 8 * 3600000).toISOString().slice(0, 10);
}

export function flashDemo(db, owner, input, create, now = Date.now()) {
  if (!["alice", "bob"].includes(owner)) throw Error("只有买家能参加活动");
  const round = flashRound(now);
  const id = round + ":" + owner;
  const claims = (db.flash ??= {});
  const existing = claims[id];
  if (!input) return existing ?? { round, phase: "ready", attempts: 0 };
  if (input.round !== round) throw Error("场次已更新，请刷新后确认");
  if (!input.action) {
    if (existing) return existing;
    if (
      Object.values(claims).filter(
        (c) => c.round === round && ["queued", "ordered"].includes(c.phase),
      ).length >= 5
    )
      throw Error("活动名额已满");
    return (claims[id] = { round, phase: "queued", created: now, attempts: 0 });
  }
  if (!existing) throw Error("请先申请名额");
  if (existing.phase !== "queued") return existing;
  existing.attempts++;
  if (input.action === "expire" || now - existing.created > 120000)
    existing.phase = "expired";
  else if (!db.products.some((p) => p.sku === "GO-MUG" && p.stock > 0))
    existing.phase = "sold_out";
  else {
    const order = create(
      { items: [{ sku: "GO-MUG", quantity: 1 }], coupon: "" },
      "flash:" + id,
    );
    existing.phase = "ordered";
    existing.order_id = order.id;
  }
  return existing;
}
