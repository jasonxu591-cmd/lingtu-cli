"""常量与平台元数据。"""

from __future__ import annotations


DEFAULT_BASE_URL = "https://api.ailingtu.com"

FILE_PRESIGN_PATH = "/openapi/file/presign"
FILE_CONFIRM_PATH = "/openapi/file/confirm"
CREATOR_PAGE_LIST_PATH = "/openapi/creatorAccount/pageList"
POST_CREATE_PATH = "/openapi/creatorPost/create"
PRODUCT_SHOP_LIST_PATH = "/openapi/tiktokshop/creatorAccount/product/listByShop"
PRODUCT_SHOWCASE_LIST_PATH = "/openapi/tiktokshop/creatorAccount/product/listByShowcase"

SUPPORTED_PLATFORMS = ("tiktok_shop", "tiktok_business")
PLATFORM_LABELS = {"tiktok_shop": "TikTok Shop (带货)", "tiktok_business": "TikTok (不带货)"}

# VIDEO = 视频；PHOTO = 带货图文（仅 tiktok_shop）
SUPPORTED_MEDIA_TYPES = ("video", "photo")
MEDIA_TYPE_API_MAP = {"video": "VIDEO", "photo": "PHOTO"}
DEFAULT_PHOTO_POST_TYPE = "MULTI_PHOTO_ONE_ANCHOR"
# 带货图文：账号须来自 TikTok Shop，且 permissions 含该权限
PHOTO_SHOPPABLE_PERMISSION = "PHOTO_SHOPPABLE_PERMISSION_PRODUCT"

# 官方支持格式：JPG / JPEG / PNG / WEBP / HEIC / BMP
IMAGE_EXTENSIONS = (".jpg", ".jpeg", ".png", ".webp", ".heic", ".bmp")
PHOTO_MIN_IMAGES = 1
PHOTO_MAX_IMAGES = 15
PHOTO_MAX_FILE_BYTES = 10 * 1024 * 1024  # 10MB

PLATFORM_API_MAP = {"tiktok_shop": "TIKTOK_SHOP", "tiktok_business": "TIKTOK_BUSINESS"}
AUTH_SOURCE_MAP = {"tiktok_shop": "TIKTOK_SHOP_CREATOR", "tiktok_business": "TIKTOK_BUSINESS_ACCOUNT_API"}

TIMEZONE_MAP: dict[str, str] = {
    "EST": "America/New_York",
    "PST": "America/Los_Angeles",
    "GB": "Europe/London",
    "CN": "Asia/Shanghai",
    "JP": "Asia/Tokyo",
    "KR": "Asia/Seoul",
    "SG": "Asia/Singapore",
    "MY": "Asia/Kuala_Lumpur",
    "ID": "Asia/Jakarta",
    "TH": "Asia/Bangkok",
    "VN": "Asia/Ho_Chi_Minh",
    "PH": "Asia/Manila",
    "MX": "America/Mexico_City",
    "BR": "America/Sao_Paulo",
    "SA": "Asia/Riyadh",
    "AE": "Asia/Dubai",
    "AU": "Australia/Sydney",
    "CA": "America/Toronto",
}

REGION_TIMEZONE_MAP: dict[str, str] = {
    "US": "America/Los_Angeles",
    "USA": "America/Los_Angeles",
    "UNITED_STATES": "America/Los_Angeles",
    "UNITED STATES": "America/Los_Angeles",
    "CA": "America/Toronto",
    "CAN": "America/Toronto",
    "MX": "America/Mexico_City",
    "MEX": "America/Mexico_City",
    "BR": "America/Sao_Paulo",
    "BRA": "America/Sao_Paulo",
    "GB": "Europe/London",
    "UK": "Europe/London",
    "JP": "Asia/Tokyo",
    "JPN": "Asia/Tokyo",
    "KR": "Asia/Seoul",
    "KOR": "Asia/Seoul",
    "SG": "Asia/Singapore",
    "SGP": "Asia/Singapore",
    "MY": "Asia/Kuala_Lumpur",
    "MYS": "Asia/Kuala_Lumpur",
    "ID": "Asia/Jakarta",
    "IDN": "Asia/Jakarta",
    "TH": "Asia/Bangkok",
    "THA": "Asia/Bangkok",
    "VN": "Asia/Ho_Chi_Minh",
    "VNM": "Asia/Ho_Chi_Minh",
    "PH": "Asia/Manila",
    "PHL": "Asia/Manila",
    "CN": "Asia/Shanghai",
    "CHN": "Asia/Shanghai",
    "SA": "Asia/Riyadh",
    "SAU": "Asia/Riyadh",
    "AE": "Asia/Dubai",
    "ARE": "Asia/Dubai",
    "AU": "Australia/Sydney",
    "AUS": "Australia/Sydney",
}

DEFAULT_SCHEDULE_TIMES = (9, 14, 19)

PRODUCT_TITLE_MAX_LENGTH = 30
POST_TITLE_MAX_LENGTH = 4000
PUBLISH_RECORDS_URL = "https://app.ailingtu.com/video-center?tab=records"

UPLOAD_TIMEOUT = 600
API_TIMEOUT = 60
