# 创作档案选材

复用生成用的工作区。按用户明确指定的名称或 ID 查找档案；同名项有歧义时请用户选定。

## 产品

```sh
lingtu inspiration products list --json
lingtu inspiration products get <product-id> --json
lingtu inspiration products document get <product-id>
lingtu inspiration products images download <product-id> <material-id> --output <本地路径> --json
lingtu inspiration products images reference-url <product-id> <material-id> --json
```

用产品文档与用户材料核对商品事实。生成图片优先使用本次申请的 1 小时参考链接。用户要求保存变更时，用 `products document save <product-id> --file <全文Markdown> --revision <详情的document.revision>`；若返回版本冲突，重新读取并核对原文。

## 角色

```sh
lingtu inspiration characters list --json
lingtu inspiration characters get <character-id> --json
lingtu inspiration characters media download <character-id> <media-id> --output <本地路径> --json
```

从详情选择用户指定的形象或声音，使用模型目录支持的输入方式。角色 ID 与私有媒体 URL 仅用于档案读取。用于视频参考时，按视频工作流上传选定的图片或音频，再用上传返回的素材 ID；生成图片需使用用户允许模型读取的参考图。只读取本次选用的素材。
