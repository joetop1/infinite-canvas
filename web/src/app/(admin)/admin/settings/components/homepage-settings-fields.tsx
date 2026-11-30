import { Button, Card, Col, Form, Input, Row, Space, Typography } from "antd";

export function HomepageSettingsFields() {
    return (
        <Card title="首页内容" style={{ marginBottom: 24 }}>
            <Typography.Paragraph type="secondary">沿用现有首页布局。填写长期可访问的图片或视频地址；视频优先于跳转链接。删除全部轮播项可隐藏轮播，保存后刷新首页生效。</Typography.Paragraph>
            <Form.List name={["public", "homepage", "banners"]}>
                {(fields, { add, remove, move }) => (
                    <>
                        {fields.map((field, index) => (
                            <Card key={field.key} size="small" title={`轮播 ${index + 1}`} style={{ marginBottom: 12 }} extra={
                                <Space>
                                    <Button size="small" disabled={index === 0} onClick={() => move(index, index - 1)}>上移</Button>
                                    <Button size="small" disabled={index === fields.length - 1} onClick={() => move(index, index + 1)}>下移</Button>
                                    <Button size="small" danger onClick={() => remove(field.name)}>删除</Button>
                                </Space>
                            }>
                                <Row gutter={16}>
                                    <Col xs={24} md={12}><Form.Item name={[field.name, "imageUrl"]} label="图片地址" rules={[{ required: true, whitespace: true, message: "请填写图片地址" }]}><Input placeholder="https://… 或 /图片路径" /></Form.Item></Col>
                                    <Col xs={24} md={12}><Form.Item name={[field.name, "alt"]} label="图片说明"><Input /></Form.Item></Col>
                                    <Col xs={24} md={12}><Form.Item name={[field.name, "videoUrl"]} label="视频地址（可选）"><Input placeholder="点击轮播后预览视频" /></Form.Item></Col>
                                    <Col xs={24} md={12}><Form.Item name={[field.name, "linkUrl"]} label="跳转链接（可选）"><Input placeholder="https://… 或 /站内路径" /></Form.Item></Col>
                                </Row>
                            </Card>
                        ))}
                        <Button onClick={() => add({ imageUrl: "", videoUrl: "", linkUrl: "", alt: "" })} disabled={fields.length >= 20} style={{ marginBottom: 24 }}>添加轮播图</Button>
                    </>
                )}
            </Form.List>
            <Row gutter={16}>
                <Col span={24}><Form.Item name={["public", "homepage", "title"]} label="介绍标题"><Input /></Form.Item></Col>
                <Col span={24}><Form.Item name={["public", "homepage", "description"]} label="介绍文案"><Input.TextArea rows={3} /></Form.Item></Col>
                <Col xs={24} md={12}><Form.Item name={["public", "homepage", "buttonText"]} label="介绍区按钮文字"><Input placeholder="留空隐藏按钮" /></Form.Item></Col>
                <Col xs={24} md={12}><Form.Item name={["public", "homepage", "buttonUrl"]} label="介绍区按钮链接"><Input placeholder="https://… 或 /站内路径" /></Form.Item></Col>
            </Row>
        </Card>
    );
}
