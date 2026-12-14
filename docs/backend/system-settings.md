---
title: 系统配置数据结构
description: settings 表中 public 和 private 配置结构说明
---

# 系统配置数据结构

系统配置保存在 `settings` 表中，目前使用以下 key：

| key | 说明 |
| --- | --- |
| `public` | 公开配置，前端可以读取 |
| `private` | 私有配置，只给后端和管理员使用 |
| `prompt-sources` | 提示词源配置，保存内置源停用列表（`disabledBuiltIn`）与自定义提示词源（`customSources`） |

## public.value

```json
{
  "modelChannel": {
    "availableModels": ["gpt-5.5", "gpt-image-2", "seedance-2.0"],
    "modelCosts": [
      { "model": "gpt-5.5", "credits": 1 },
      { "model": "gpt-image-2", "credits": 10 },
      { "model": "seedance-2.0", "credits": 0.66 },
      { "model": "seedance-2.0", "resolution": "720", "credits": 3 }
    ],
    "defaultModel": "gpt-image-2",
    "defaultImageModel": "gpt-image-2",
    "defaultTextModel": "gpt-5.5",
    "systemPrompt": "",
    "allowCustomChannel": true
  },
  "auth": {
    "allowRegister": true,
    "linuxDo": {
      "enabled": false
    }
  }
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `modelChannel` | object | 模型渠道公开配置组 |
| `auth` | object | 认证相关公开配置 |

`modelChannel` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `availableModels` | string[] | 系统可用模型；保存设置时会自动合并所有已启用私有渠道的模型 |
| `modelCosts` | object[] | 模型算力点配置，视频模型可按分辨率设置每秒单价；图片按张、文本和音频按次预扣，上游失败时返还；视频智能时长 `-1` 按 15 秒计算，未配置默认不扣除 |
| `defaultModel` | string | 默认模型，从 `availableModels` 中选择；为空或失效时优先选择文本模型 |
| `defaultImageModel` | string | 默认图片模型，从 `availableModels` 中选择；为空或失效时优先选择 `seedream`、`image`、`gpt-image` 模型 |
| `defaultVideoModel` | string | 默认视频模型，从 `availableModels` 中选择；为空或失效时优先选择 `seedance`、`video` 模型 |
| `defaultTextModel` | string | 默认文本模型，从 `availableModels` 中选择；为空或失效时优先选择非图片/视频模型 |
| `systemPrompt` | string | 系统提示词 |
| `allowCustomChannel` | boolean | 是否允许用户在配置弹窗中切换为本地直连渠道，默认允许 |

`modelCosts` 每项字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `model` | string | 模型名称 |
| `resolution` | string | 可选，视频分辨率；同一模型可配置多条分辨率覆盖单价，未匹配时使用该模型未设置分辨率的默认单价 |
| `credits` | number | 图片每张、视频每秒、文本和音频每次调用预扣的算力点，最多保留两位小数 |
| `billingRule` | string | 可选的计费模板。空值沿用该模型的原有计费规则 |
| `imagePricing` | object | Fal 图片计费配置，随模型主行保存。模型渠道需启用统一模型适配 |

在「公开配置 → 算力点定价」选择图片计费模板后，可配置 `imagePricing.tiers`。每档填写包含边界的 `maxPixels`、每张输出的 `credits` 和可选的官方尺寸枚举 `sizes`。结构化尺寸按提交的宽 × 高匹配最小满足的像素上限。默认枚举 `defaultSize` 用于 Fal 请求尺寸为空或为自动时。

| 模板 | 计算方式 |
| --- | --- |
| `image_pixels` | 按像素档单价和输出张数计费 |
| `image_pixels_with_references` | 每张输出另收 `inputImageCredits` × 参考图张数 |
| `image_result_count` | 按 `maxOutputImages` 限制 Fal 的 `max_images`，输入图费每次收取一次，底图和所有返回图层各算一张 |

预扣使用提交时的价格，完成后根据 Fal 返回的图片张数退还差额。档位价和输入图费最多保存四位小数，合计金额再四舍五入到两位小数。

用户侧请求模式：

| 模式 | 说明 |
| --- | --- |
| 云端渠道 | 使用后端 `/api/v1/*` 代理接口，请求会按模型名匹配 `private.value.channels` 中的可用渠道 |
| 本地直连 | 默认可选；`allowCustomChannel` 关闭后不可选，用户在浏览器本地配置 `baseUrl`、`apiKey` 和模型列表后直接请求模型接口 |

`auth` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `allowRegister` | boolean | 是否允许用户注册，默认允许；关闭后注册入口隐藏，注册接口拒绝新用户创建 |
| `linuxDo.enabled` | boolean | 是否开启 Linux.do 登录 |

## private.value

```json
{
  "channels": [
    {
      "protocol": "openai",
      "name": "默认渠道",
      "baseUrl": "https://api.example.com",
      "apiKey": "sk-xxx",
      "models": ["gpt-5.5", "gpt-image-2"],
      "weight": 1,
      "enabled": true,
      "remark": ""
    }
  ],
  "promptSync": {
    "enabled": true,
    "cron": "0 0 * * *"
  }
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `channels` | object[] | 模型渠道列表 |
| `promptSync` | object | GitHub 远程提示词定时同步配置 |

`channels` 每项字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `protocol` | string | 协议，支持 OpenAI、Gemini、Grok2API、MiniMax、APIMart、KIE、MiMo |
| `name` | string | 渠道名称 |
| `baseUrl` | string | 渠道接口地址 |
| `apiKey` | string | 渠道密钥 |
| `models` | string[] | 该渠道可用模型 |
| `parameterTranslation` | string | 渠道自定传参转译原文，按 `models` 中的真实模型名称配置；空值沿用默认调用 |
| `imageUpscalePolicies` | object | 统一适配的 Fal 渠道按模型 ID 配置图片放大，包含 `maxInputImages`、`resolutions` 和 `defaultResolution` |
| `weight` | number | 渠道权重；同一模型有多个可用渠道时按权重随机 |
| `enabled` | boolean | 是否启用 |
| `remark` | string | 备注 |

后端调用模型时，会从已启用、已配置 `baseUrl` 和 `apiKey`、且 `models` 包含目标模型的渠道中选择一个。

公开渠道信息增加 `parameterTranslationModels: string[]`，只列出已配置生成请求且允许使用的模型名，供前端选择调用入口；不公开转译原文和密钥。个人渠道原文随用户 `modelConfig.channelTranslations` 保存，每项为 `{ channelId, parameterTranslation }`，与外部 `localChannels` 的 URL、密钥和模型配置分开。

「模型管理」保存图片放大配置时按 Fal 官方规范校验 `image_urls` 和 `resolution`。只允许一张原图且只开放一个档位时可用按次价格。多图或多档位时按输出图片计价，每个开放档位都需设置单价。请求会按原图数预扣，再按实际返回图片数结算。

`promptSync` 字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `enabled` | boolean | 是否开启定时同步，默认开启 |
| `cron` | string | Cron 表达式，默认每天 0 点 |

### OpenRouter 多媒体渠道

协议 `openrouter`，默认地址 `https://openrouter.ai/api/v1`。拉取 `/models`、`/images/models`、`/videos/models`，按输出类型分类；渠道配置的 `modelMetadata` 保存官方模型名称及能力快照。支持文字、图片生成／编辑和异步视频；音频专用模型暂不加入目录。需重新拉取并确认模型以更新快照。
