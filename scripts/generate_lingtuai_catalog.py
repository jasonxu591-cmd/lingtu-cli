"""Generate the fixed CLI route catalog from a reviewed ailingtu.com/openapi.json."""
import argparse
import hashlib
import json
import re
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("spec", type=Path)
parser.add_argument("--check", action="store_true")
args = parser.parse_args()
spec = json.loads(args.spec.read_text())
schemas = spec["components"]["schemas"]


def fields(schema):
    if "$ref" in schema:
        return fields(schemas[schema["$ref"].split("/")[-1]])
    required = set(schema.get("required", []))
    names = set(schema.get("properties", {}))
    for part in schema.get("allOf", []):
        req, props = fields(part)
        required.update(req)
        names.update(props)
    variants = [fields(part) for part in schema.get("oneOf", [])]
    if variants:
        required.update(set.intersection(*(v[0] for v in variants)))
        names.update(set.union(*(v[1] for v in variants)))
    return required, names


catalog = {}
for path, methods in sorted(spec["paths"].items()):
    for method, op in methods.items():
        assert path.startswith("/openapi/") and method in {"get", "post"}
        name = re.sub(r"([a-z0-9])([A-Z])", r"\1-\2", op["operationId"]).lower().replace("tik-tok", "tiktok")
        assert name not in catalog
        params = op.get("parameters", [])
        required = {p["name"] for p in params if p.get("required")}
        names = {p["name"] for p in params}
        content = op.get("requestBody", {}).get("content", {})
        for media, body in content.items():
            assert media in {"application/json", "multipart/form-data"}
            req, props = fields(body["schema"])
            required.update(req)
            names.update(props)
        catalog[name] = dict(method=method.upper(), path=path, summary=op["summary"],
                             required=sorted(required), fields=sorted(names))
        if "multipart/form-data" in content:
            catalog[name]["multipart"] = True

target = Path(__file__).resolve().parents[1] / "internal/systems/lingtuai/openapi_catalog.json"
canonical = json.dumps(spec, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()
baseline = {"version": spec["info"]["version"], "sha256": hashlib.sha256(canonical).hexdigest(),
            "source": "https://ailingtu.com/openapi.json", "operations": catalog}
output = json.dumps(baseline, ensure_ascii=False, sort_keys=True, indent=2) + "\n"
if args.check:
    if target.read_text() != output:
        raise SystemExit("Official OpenAPI contract changed; review the changelog, migration guide and affected CLI commands")
else:
    target.write_text(output)
