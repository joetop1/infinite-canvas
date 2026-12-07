import { Button, Card, Col, Form, Input, Row, Space, Switch, Typography } from "antd";

export function AnnouncementSettingsFields() {
    return <Card size="small" title="顶部公告栏" className="@container" style={{ marginBottom: 16 }} extra={
        <Form.Item name={["public", "announcements", "enabled"]} valuePropName="checked" noStyle><Switch size="small" aria-label="显示顶部公告栏" checkedChildren="显示" unCheckedChildren="隐藏" /></Form.Item>
    }>
        <Typography.Paragraph type="secondary" className="!mb-3 !text-xs">每 5 秒切换，悬停暂停。保存后刷新生效；更新后已关闭旧公告的访客可再次看到。没有启用项时隐藏公告栏。</Typography.Paragraph>
        <Form.List name={["public", "announcements", "items"]}>
            {(fields, { add, remove, move }) => <>
                <div className="mb-3 grid gap-3 @3xl:grid-cols-2">
                    {fields.map((field, index) => <Card size="small" key={field.key}>
                        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                            <Space size={8}>
                                <Typography.Text strong>{`公告 ${index + 1}`}</Typography.Text>
                                <Form.Item name={[field.name, "enabled"]} valuePropName="checked" noStyle><Switch size="small" aria-label={`公告 ${index + 1} 启用状态`} checkedChildren="启用" unCheckedChildren="停用" /></Form.Item>
                            </Space>
                            <Space size={4} wrap>
                                <Button size="small" disabled={index === 0} onClick={() => move(index, index - 1)}>上移</Button>
                                <Button size="small" disabled={index === fields.length - 1} onClick={() => move(index, index + 1)}>下移</Button>
                                <Button size="small" danger onClick={() => remove(field.name)}>删除</Button>
                            </Space>
                        </div>
                        <Form.Item className="!mb-3" name={[field.name, "text"]} label="公告文案" rules={[{ required: true, whitespace: true, message: "请填写公告文案" }]}><Input.TextArea size="small" autoSize={{ minRows: 2, maxRows: 4 }} maxLength={1000} showCount /></Form.Item>
                        <Row gutter={[12, 8]}>
                            <Col xs={24} md={14}><Form.Item className="!mb-0" name={[field.name, "linkUrl"]} label="跳转链接（可选）"><Input size="small" placeholder="https://… 或 /站内路径" /></Form.Item></Col>
                            <Col xs={24} md={10}><Form.Item className="!mb-0" name={[field.name, "linkText"]} label="链接文字（可选）"><Input size="small" maxLength={80} placeholder="查看详情" /></Form.Item></Col>
                        </Row>
                    </Card>)}
                </div>
                <Space wrap>
                    <Button size="small" type="dashed" disabled={fields.length >= 20} onClick={() => add({ enabled: true, text: "", linkUrl: "", linkText: "查看详情" })}>添加公告</Button>
                    <Typography.Text type="secondary" className="!text-xs">{fields.length} / 20</Typography.Text>
                </Space>
            </>}
        </Form.List>
    </Card>;
}
