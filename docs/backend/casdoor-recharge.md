# Casdoor 算力点充值接入

该接入使用当前 Casdoor 登录的 Issuer，默认关闭。仅给已通过同一个 Casdoor 账号登录画布的用户入账，不按邮箱、昵称合并账号，也不支持本地账号自动绑定。

## Canvas 配置

进入「后台 → 系统设置 → 私有配置 → Casdoor 算力点充值」：

1. 先启用并配置 Casdoor 登录。
2. 填写 Casdoor 组织名称、后端查询 Client ID/API Key 及密钥。查询凭据需要读取该组织的 `get-payments`、`get-payment`、`get-user`，并可调用本组织付款的 `notify-payment` 状态核对接口。客户端使用 HTTP Basic Auth，密钥仅保存在后端；保存时留空保留原值。
3. 自行生成至少 32 字符的随机支付通知密钥。不要使用登录密码或把密钥写在通知 URL 中。
4. 添加与 Casdoor 商品对应的套餐，填写商品 Name、显示名称、币种、金额和点数。金额使用最小货币单位：CNY 100 分 = 1 元，USD 100 美分 = 1 美元。支持 CNY、USD、EUR。初次保存时记录启用时间，只核对之后创建的交易。
5. 开启充值并保存。已保存商品的币种、金额及点数固定；调价或改点数请创建新商品。停售时关闭套餐开关，保留旧映射以处理在途付款。

## Casdoor 配置

- 创建普通的固定金额商品，商品组织、Name、币种和价格与 Canvas 配置相同。单次购买只包含一个商品；暂不支持自定义金额、优惠后不同实付金额或组合商品自动入账。不要使用 Dummy 模拟支付。
- Stripe 商品的 Success URL 留空，沿用 Casdoor 官方付款结果页。Casdoor 4.33.0 在该页触发 `/api/notify-payment/组织/付款编号`，向 Stripe 查询实付状态；自定义地址直接返回 Canvas 会跳过此步骤。该接口不是验签的 Stripe 通用 Webhook 接收端，不要直接填写到 Stripe 后台。
- 配置 Webhook：事件 `notify-payment`，方法 `POST`，URL `https://你的画布域名/api/payments/casdoor/webhook`。添加请求头 `X-Canvas-Payment-Secret`，值与 Canvas 的支付通知密钥一致。通知请求体使用 Casdoor 默认 Record 格式，保留 `action`、`response`、`requestUri`，不需要自定义付款金额或点数。
- 确保上述查询凭据确实具有本组织付款记录和用户记录的读取权限。不同 Casdoor 版本的 API 权限设置可能不同，需要用实际实例验收；没有权限时不会加点。

## 用户使用与补单

用户头像菜单进入「算力点充值」，选择套餐后在 Casdoor 完成支付，使用同一账号。官方结果页确认付款后，支付通知会触发核对和入账。Canvas 后台启动时及每轮结束 30 秒后自动核对本组织 Stripe 付款，即使付款页面关闭或通知漏送也能补核；原充值页每 15 秒刷新到账记录。

后台先校验套餐金额、币种、创建时间与付款身份，再对 Created 状态调用 Casdoor 官方状态同步并重新读取核实；不会创建支付或再次扣款。每轮最多分页读取 1000 条，超限或查询失败写服务日志；每轮最多两分钟且不重叠。停用充值会停止下一轮同步，历史停用套餐保留映射处理在途订单。

需要主动重查时，用户也可在充值页输入 `组织/交易名称` 重新核对。服务器重新读取 Casdoor 的付款记录和付款用户，只允许给当前账号核对；付款尚未成功、金额/币种不符、模拟支付、启用之前的历史交易及未登录过画布的账号不会入账。修复配置或完成首次登录后可重发原通知或核对同一交易。

相同 Issuer 和交易编号对应唯一入账记录；记录、余额与算力流水原子提交，重复通知和并发确认不会重复加点。管理后台算力点日志中可查看「在线充值」。用户充值页保留最近 100 条到账记录。关闭充值时通知不会入账，需在恢复后重送或核对。

## 验收与范围

发布包提供接入代码，不会替你创建支付商户、商品或修改真实 Casdoor 设置。上线收款前需要验证实际 Casdoor 版本、查询权限、Webhook 和一笔真实的小额付款。当前没有执行真实付款。

退款、拒付和争议没有自动扣回点数的实现，需要管理员核对原交易和算力点消耗后人工处理。不要把该版本当成已经通过实际支付验收的商用支付系统。

参考：
- https://casdoor.ai/docs/products/product/
- https://casdoor.ai/docs/products/payment/
- https://casdoor.ai/docs/webhooks/overview/
- https://github.com/casdoor/casdoor/blob/master/object/token_jwt.go
