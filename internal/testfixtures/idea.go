// Package testfixtures contains sanitized API examples from idea public docs.
// Test-only consumer data; never registered as a backend or linked into the CLI.
package testfixtures

const IdeaContract = `{
  "filters": {
    "application/json": [
      {
        "kind": "industry",
        "name": "示例行业",
        "parent": ""
      }
    ]
  },
  "search": {
    "application/json": {
      "items": [
        {
          "id": "example-case",
          "number": 1,
          "featured": 0,
          "title": "清洁用品前后对比（示例）",
          "originalUrl": "https://www.tiktok.com/@example_creator/photo/1234567890",
          "industry": "示例行业",
          "productType": "示例商品类型",
          "creationType": "实拍",
          "category1": "示例一级类目",
          "category2": "示例二级类目",
          "contentType": "前后对比",
          "highlights": "通过同一位置的清洁前后对比说明效果。",
          "body": "",
          "originalAuthor": "example_creator",
          "sourceDate": "2026-10-01",
          "images": [
            {
              "id": "example-image",
              "url": "https://media.example/image.webp",
              "width": 1080,
              "height": 1440
            }
          ],
          "coverOnly": true,
          "submitter": "编辑精选",
          "favoriteCount": 0,
          "metrics": {
            "views": "12000",
            "likes": "300",
            "comments": null,
            "shares": null,
            "saves": null
          },
          "fetchedAt": "2026-10-02T00:00:00.000Z",
          "hasSourceData": true,
          "matchReason": "案例说明记录了前后对比手法。"
        }
      ],
      "total": 1,
      "page": 1,
      "pages": 1,
      "searchId": "example-search",
      "searchLogId": "example-log",
      "understanding": "查找展示清洁效果的案例",
      "query": "突出清洁效果的前后对比案例"
    }
  },
  "case": {
    "application/json": {
      "id": "example-case",
      "number": 1,
      "featured": 0,
      "title": "清洁用品前后对比（示例）",
      "originalUrl": "https://www.tiktok.com/@example_creator/photo/1234567890",
      "industry": "示例行业",
      "productType": "示例商品类型",
      "creationType": "实拍",
      "category1": "示例一级类目",
      "category2": "示例二级类目",
      "contentType": "前后对比",
      "highlights": "通过同一位置的清洁前后对比说明效果。",
      "body": "示例文案，用于展示接口结构，不是真实案例。",
      "originalAuthor": "example_creator",
      "sourceDate": "2026-10-01",
      "images": [
        {
          "id": "example-image",
          "url": "https://media.example/image.webp",
          "width": 1080,
          "height": 1440
        }
      ],
      "coverOnly": true,
      "submitter": "编辑精选",
      "favoriteCount": 0,
      "metrics": {
        "views": "12000",
        "likes": "300",
        "comments": null,
        "shares": null,
        "saves": null
      },
      "fetchedAt": "2026-10-02T00:00:00.000Z",
      "hasSourceData": true
    },
    "text/markdown": "# 清洁用品前后对比（示例）\n\n案例链接：https://create.ailingtu.cn/cases/example-case\n\n原作者：example_creator\n\n以下为示例参考素材。\n"
  },
  "remakes": {
    "application/json": {
      "items": [
        {
          "id": "example-remake",
          "name": "清洁用品对比复刻（示例）",
          "creationDate": "2026-10-03",
          "cover": null
        }
      ]
    }
  },
  "remake": {
    "application/json": {
      "id": "example-remake",
      "versionId": "example-version",
      "referenceVersionId": "example-reference",
      "name": "清洁用品对比复刻（示例）",
      "productName": "示例清洁用品",
      "productDescription": "示例商品资料",
      "requirements": "前后对比",
      "prompt": "示例记录，不代表推荐提示词。",
      "toolNotes": "未记录具体工具",
      "creationDate": "2026-10-03",
      "outputTitle": "示例成品标题",
      "outputBody": "示例成品文案",
      "tags": "前后对比",
      "commentGuide": "",
      "notes": "",
      "inputs": [],
      "outputs": [],
      "reference": {
        "id": "example-reference",
        "title": "清洁用品前后对比（示例）",
        "body": "示例文案，用于展示接口结构，不是真实案例。",
        "originalAuthor": "example_creator",
        "originalUrl": "https://www.tiktok.com/@example_creator/photo/1234567890",
        "images": []
      },
      "librarySnapshotId": "",
      "librarySnapshot": null,
      "libraryAccess": true
    }
  }
}`
