export type Announcement = { enabled: boolean; text: string; linkText: string; linkUrl: string };
export type AnnouncementSettings = { enabled: boolean; items: Announcement[]; revision?: string };

const defaultAnnouncements: Announcement[] = [
    { enabled: true, text: "TokenDance X 百亿 Token 补贴，一键登录即可接入，SD 2 Mini 低至 0.09元/秒", linkText: "查看详情", linkUrl: "https://tokendance.space/" },
    { enabled: true, text: "无限画布现已支持 RunningHub X ComfyUI 工作流", linkText: "", linkUrl: "" },
    { enabled: true, text: "微信交流群现已开放", linkText: "扫码加入", linkUrl: "https://qr.tdeh.uk/ai" },
    { enabled: true, text: "选生图、视频 API 前，先用模真真免费查真假、比价格", linkText: "查看详情", linkUrl: "https://mozhenzhen.com/go/infinite-canvas" },
];

export function resolveAnnouncements(value?: AnnouncementSettings | null): AnnouncementSettings {
    return value ?? { enabled: true, items: defaultAnnouncements.map((item) => ({ ...item })) };
}
