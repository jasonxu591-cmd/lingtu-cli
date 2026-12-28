# 索引约定

已有库优先原位补充、保留未知字段。以下结构与项目现有的多组索引兼容。路径以产品根目录为基准，用相对路径；同一来源按内容校验，文件名变化不会产生新素材身份。

```json
{
  "product": "帆布包",
  "relative_to_index": "..",
  "asset_groups": ["product_references", "selected_photos", "comparison_photos", "shop_assets"],
  "preview": "AI参考图/选图预览.jpg",
  "confirmed": {"色款": "用户确认照片中为橄榄绿款"},
  "pending": {"内衬": "缺少内侧实拍"},
  "product_references": [{
    "id": "B01", "path": "AI参考图/产品图/B01-橄榄绿正面.jpg",
    "sources": ["实拍原片/正面.heic"], "color": "橄榄绿", "view": "正面",
    "uses": ["封面", "提手结构"], "features": ["双提手", "正面贴袋"],
    "use_mode": "生图主参考", "sha256": "<填写此文件的实际SHA-256>"
  }],
  "selected_photos": [], "comparison_photos": [], "shop_assets": [],
  "page_lookup": [{"page": "正面款式", "color": "橄榄绿", "primary": ["B01"], "optional": []}]
}
```

- `product_references` 是商品单品、色款和细节，`selected_photos` 是动作或场景实拍，`comparison_photos` 是组合，`shop_assets` 是原始商品页资料。按需保留实际分组。默认预览前三类；其他分组纳入总览可通过 `preview_groups` 指定。生图参考、规格核对和辅助观察在 `use_mode` 区分。供生图的精选项（含商家辅助图）用 `path` 指向精选图库中的独立图片，用 `sources` 保留原件路径。清晰原件按原格式复制，同一内容复用已有 ID。仅作资料核对、归档或近似备选的图片可沿用原件路径。
- 每条活动记录使用全库唯一的稳定 `id`，并以 `path` 指向实际图。记录可见内容、颜色、角度、用途、来源和限制。裁图增加裁框或说明，组合图增加有顺序的 `parents`（父图 ID 数组）、`sources` 及左右/步骤标记；抽帧保留视频路径与时间；校订图记录 `local_revision`（依据、改动、日期、旧错图的实际 SHA-256 数组 `replaced_sha256`）。对有已知真伪冲突的历史记录用 `status: archived` 并将文件移出日常输入区。
- `page_lookup` 中的 `primary`、`optional` 均引用真实编号。文字资料同样可为尺码页的首选，但在 `use` 指明「读数核对」；实际生成时调用对应的商品图。`preview` 只供挑选，按编号取图。`raw_index` 可选，用于精选以外的原片。
- 人读清单应有「从哪开始」「确认与待确认」「页面能用哪些图」「缺口和来源」。使用少量实例解释如何挑选，详细指纹、变体与父图关系集中写在 JSON。首建、更新和迁移完成后，都用校验脚本检查当前库；新库先建好预览再做完整校验。
