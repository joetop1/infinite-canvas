import { Button, Card, Col, Form, Input, Row, Space, Typography } from "antd";

export function HomepageSettingsFields() {
    return (
        <Card size="small" title="首页内容" className="@container" style={{ marginBottom: 16 }}>
            <Typography.Paragraph type="secondary" className="!mb-3 !text-xs">填写长期可访问的图片或视频地址，视频优先于跳转链接。删除全部轮播项可隐藏轮播；保存后刷新首页生效。</Typography.Paragraph>
            <Form.List name={["public", "homepage", "banners"]}>
                {(fields, { add, remove, move }) => (
                    <>
                        <div className="mb-3 grid gap-3 @3xl:grid-cols-2">
                            {fields.map((field, index) => (
                                <Card key={field.key} size="small">
                                    <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                                        <Typography.Text strong>{`轮播 ${index + 1}`}</Typography.Text>
                                        <Space size={4} wrap>
                                            <Button size="small" disabled={index === 0} onClick={() => move(index, index - 1)}>上移</Button>
                                            <Button size="small" disabled={index === fields.length - 1} onClick={() => move(index, index + 1)}>下移</Button>
                                            <Button size="small" danger onClick={() => remove(field.name)}>删除</Button>
                                        </Space>
                                    </div>
                                    <Row gutter={[12, 8]}>
                                        <Col xs={24} md={12}><Form.Item className="!mb-0" name={[field.name, "imageUrl"]} label="图片地址" rules={[{ required: true, whitespace: true, message: "请填写图片地址" }]}><Input size="small" placeholder="https://… 或 /图片路径" /></Form.Item></Col>
                                        <Col xs={24} md={12}><Form.Item className="!mb-0" name={[field.name, "alt"]} label="图片说明"><Input size="small" /></Form.Item></Col>
                                        <Col xs={24} md={12}><Form.Item className="!mb-0" name={[field.name, "videoUrl"]} label="视频地址（可选）"><Input size="small" placeholder="点击轮播后预览视频" /></Form.Item></Col>
                                        <Col xs={24} md={12}><Form.Item className="!mb-0" name={[field.name, "linkUrl"]} label="跳转链接（可选）"><Input size="small" placeholder="https://… 或 /站内路径" /></Form.Item></Col>
                                    </Row>
                                </Card>
                            ))}
                        </div>
                        <Space wrap className="mb-4">
                            <Button size="small" type="dashed" onClick={() => add({ imageUrl: "", videoUrl: "", linkUrl: "", alt: "" })} disabled={fields.length >= 20}>添加轮播图</Button>
                            <Typography.Text type="secondary" className="!text-xs">{fields.length} / 20</Typography.Text>
                        </Space>
                    </>
                )}
            </Form.List>
            <Row gutter={[12, 12]}>
                <Col span={24}><Form.Item className="!mb-0" name={["public", "homepage", "title"]} label="介绍标题"><Input size="small" /></Form.Item></Col>
                <Col span={24}><Form.Item className="!mb-0" name={["public", "homepage", "description"]} label="介绍文案"><Input.TextArea size="small" autoSize={{ minRows: 2, maxRows: 4 }} /></Form.Item></Col>
                <Col xs={24} md={12}><Form.Item className="!mb-0" name={["public", "homepage", "buttonText"]} label="介绍区按钮文字"><Input size="small" placeholder="留空隐藏按钮" /></Form.Item></Col>
                <Col xs={24} md={12}><Form.Item className="!mb-0" name={["public", "homepage", "buttonUrl"]} label="介绍区按钮链接"><Input size="small" placeholder="https://… 或 /站内路径" /></Form.Item></Col>
            </Row>
        </Card>
    );
}
