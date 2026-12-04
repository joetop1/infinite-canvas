import { Button, Card, Col, Form, Input, InputNumber, Row, Select, Space, Switch, Typography } from "antd";

export function RechargeSettingsFields() {
    return <Card size="small" title="Casdoor 算力点充值" style={{ marginBottom: 16 }}>
        <Typography.Paragraph type="secondary">付款账号须先通过 Casdoor 登录画布。仅支持固定金额、单个商品；请勿使用模拟支付或优惠券。套餐保存后，修改金额或点数须创建新商品，旧套餐可停用。</Typography.Paragraph>
        <Row gutter={16}>
            <Col xs={24} md={6}><Form.Item name={["private", "recharge", "enabled"]} label="开启充值" valuePropName="checked"><Switch /></Form.Item></Col>
            <Col xs={24} md={18}><Form.Item name={["private", "recharge", "organization"]} label="Casdoor 组织名称"><Input /></Form.Item></Col>
            <Col xs={24} md={12}><Form.Item name={["private", "recharge", "apiKey"]} label="查询 Client ID / API Key"><Input /></Form.Item></Col>
            <Col xs={24} md={12}><Form.Item name={["private", "recharge", "apiSecret"]} label="查询密钥"><Input.Password placeholder="留空保留原密钥" /></Form.Item></Col>
            <Col span={24}><Typography.Paragraph type="secondary">查询凭据需能读取本组织的 get-payment 和 get-user；只在后端使用，不发送给浏览器。</Typography.Paragraph></Col>
            <Col span={24}><Form.Item name={["private", "recharge", "webhookSecret"]} label="支付通知密钥（至少 32 位）"><Input.Password placeholder="自行生成随机密钥，留空保留原密钥" /></Form.Item></Col>
        </Row>
        <Typography.Paragraph>在 Casdoor 配置 POST 通知到本站 <Typography.Text code>/api/payments/casdoor/webhook</Typography.Text>，选择 <Typography.Text code>notify-payment</Typography.Text> 事件，并设置请求头 <Typography.Text code>X-Canvas-Payment-Secret</Typography.Text> 为上面的密钥。商品 Success URL 设置为本站 <Typography.Text code>/recharge</Typography.Text> 的完整地址。</Typography.Paragraph>
        <Form.List name={["private", "recharge", "packages"]}>
            {(fields, { add, remove }) => <>
                {fields.map((field) => <Card size="small" key={field.key} style={{ marginBottom: 12 }} title={`套餐 ${field.name + 1}`} extra={<Space><Form.Item name={[field.name, "enabled"]} valuePropName="checked" noStyle><Switch checkedChildren="出售" unCheckedChildren="停用" /></Form.Item><Button size="small" onClick={() => remove(field.name)}>移除未保存项</Button></Space>}>
                    <Row gutter={16}>
                        <Col xs={24} md={12}><Form.Item name={[field.name, "product"]} label="Casdoor 商品名称（Name）"><Input placeholder="例如 credits-1000" /></Form.Item></Col>
                        <Col xs={24} md={12}><Form.Item name={[field.name, "name"]} label="套餐显示名称"><Input /></Form.Item></Col>
                        <Col xs={24} md={8}><Form.Item name={[field.name, "currency"]} label="币种"><Select options={["CNY", "USD", "EUR"].map((value) => ({ value, label: value }))} /></Form.Item></Col>
                        <Col xs={24} md={8}><Form.Item name={[field.name, "priceMinor"]} label="金额（分／美分，100 = 1 元）"><InputNumber min={1} max={100000000} precision={0} style={{ width: "100%" }} /></Form.Item></Col>
                        <Col xs={24} md={8}><Form.Item name={[field.name, "credits"]} label="到账算力点"><InputNumber min={1} max={1000000000} precision={0} style={{ width: "100%" }} /></Form.Item></Col>
                    </Row>
                </Card>)}
                <Button onClick={() => add({ product: "", name: "", currency: "CNY", priceMinor: 100, credits: 100, enabled: true, since: "" })}>添加套餐</Button>
            </>}
        </Form.List>
    </Card>;
}
