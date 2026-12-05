import { Button, Card, Col, Form, Input, Row, Space, Switch, Typography } from "antd";

export function AnnouncementSettingsFields() {
    return <Card title="顶部公告栏" style={{ marginBottom: 24 }}>
        <Typography.Paragraph type="secondary">保留现有布局和 5 秒轮播，鼠标悬停时暂停。保存后刷新页面生效；更新公告后，已关闭旧公告的访客可看到新内容。没有启用的公告时隐藏公告栏。</Typography.Paragraph>
        <Form.Item name={["public", "announcements", "enabled"]} label="显示顶部公告栏" valuePropName="checked"><Switch /></Form.Item>
        <Form.List name={["public", "announcements", "items"]}>
            {(fields, { add, remove, move }) => <>
                {fields.map((field, index) => <Card size="small" key={field.key} title={`公告 ${index + 1}`} style={{ marginBottom: 12 }} extra={<Space wrap>
                    <Form.Item name={[field.name, "enabled"]} valuePropName="checked" noStyle><Switch checkedChildren="启用" unCheckedChildren="停用" /></Form.Item>
                    <Button size="small" disabled={index === 0} onClick={() => move(index, index - 1)}>上移</Button>
                    <Button size="small" disabled={index === fields.length - 1} onClick={() => move(index, index + 1)}>下移</Button>
                    <Button size="small" danger onClick={() => remove(field.name)}>删除</Button>
                </Space>}>
                    <Form.Item name={[field.name, "text"]} label="公告文案" rules={[{ required: true, whitespace: true, message: "请填写公告文案" }]}><Input.TextArea rows={2} maxLength={1000} showCount /></Form.Item>
                    <Row gutter={16}>
                        <Col xs={24} md={16}><Form.Item name={[field.name, "linkUrl"]} label="跳转链接（可选）"><Input placeholder="https://… 或 /站内路径" /></Form.Item></Col>
                        <Col xs={24} md={8}><Form.Item name={[field.name, "linkText"]} label="链接文字（可选）"><Input maxLength={80} placeholder="查看详情" /></Form.Item></Col>
                    </Row>
                </Card>)}
                <Button disabled={fields.length >= 20} onClick={() => add({ enabled: true, text: "", linkUrl: "", linkText: "查看详情" })}>添加公告</Button>
            </>}
        </Form.List>
    </Card>;
}
