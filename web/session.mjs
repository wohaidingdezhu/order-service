// 令牌仅保存在本机 Node 进程。每个演示身份独享会话，并发请求共用同一次续期。
export function sessionFor(base, credential, request = fetch) {
  let pair, pending;
  const exchange = async (suffix, token) => {
    const res = await request(base + "/v2/session" + suffix, {
      method: "POST",
      headers: { Authorization: "Bearer " + token },
      signal: AbortSignal.timeout(4000),
      redirect: "error",
    });
    if (res.status === 401 && suffix) return exchange("", credential);
    if (!res.ok) throw Error("本机会话创建失败");
    return res.json();
  };
  return async function access(rejected) {
    if (
      pair &&
      pair.access_token !== rejected &&
      pair.expires_at * 1000 > Date.now() + 30000
    )
      return pair.access_token;
    if (!pending) {
      pending = (
        pair
          ? exchange("/refresh", pair.refresh_token)
          : exchange("", credential)
      )
        .then((next) => {
          pair = next;
          return next.access_token;
        })
        .finally(() => {
          pending = undefined;
        });
    }
    return pending;
  };
}
