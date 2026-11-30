export type HomeBanner = { imageUrl: string; videoUrl?: string; linkUrl?: string; alt: string };
export type HomepageSettings = {
    banners: HomeBanner[];
    title: string;
    description: string;
    buttonText: string;
    buttonUrl: string;
};

const DEFAULT_BANNERS: HomeBanner[] = [
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.7/img/infinite-canvas/88.webp", videoUrl: "", linkUrl: "https://88api.ai/sign-up?aff=25ty", alt: "1" },
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.6/img/infinite-canvas/metaso.webp", videoUrl: "", linkUrl: "https://metaso.cn/minimax-h3/?s=tt", alt: "2" },
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.5/img/infinite-canvas/3ddirectortl.webp", videoUrl: "", linkUrl: "", alt: "3" },
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.4/img/infinite-canvas/agent.webp", videoUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.4/img/infinite-canvas/agent.webm", linkUrl: "", alt: "4" },
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.4/img/infinite-canvas/panorama.webp", videoUrl: "", linkUrl: "", alt: "5" },
    { imageUrl: "https://gcore.jsdelivr.net/gh/tigerowo/cdn-tdeh@v0.4/img/infinite-canvas/3ddirector.webp", videoUrl: "", linkUrl: "", alt: "6" },
];

export const defaultHomepage: HomepageSettings = {
    banners: DEFAULT_BANNERS,
    title: "沉淀每一次好结果",
    description: "收藏稳定出图的提示词、参考风格和结果图片，让下一次创作从已有经验开始。",
    buttonText: "提示词仓库",
    buttonUrl: "https://prompts.tdeh.top/",
};

export function resolveHomepage(value?: Partial<HomepageSettings> | null): HomepageSettings {
    return { ...defaultHomepage, ...value, banners: value?.banners ?? DEFAULT_BANNERS };
}
