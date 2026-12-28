"""Maintain self-contained Skill copies from one repository-owned template."""
import argparse
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def sync(write=False):
    content = (ROOT / 'scripts/templates/setup-response.md').read_bytes()
    targets = sorted((ROOT / 'skills').glob('*/references/setup-response.md'))
    if len(targets) != 5:
        raise SystemExit('Expected all five Skill guidance files')
    stale = []
    copies = [(target, content) for target in targets]
    for rel in ("scripts/product_lookup.py", "references/product-lookup.md"):
        source = (ROOT / "scripts/templates" / Path(rel).name).read_bytes()
        for skill in ("content-create", "content-inspiration", "xhs-remake"):
            copies.append((ROOT / "skills" / ("lingtu-" + skill) / rel, source))
    for target, content in copies:
        if not target.exists() or target.read_bytes() != content:
            if write:
                target.write_bytes(content)
            else:
                stale.append(str(target.relative_to(ROOT)))
    if stale:
        raise SystemExit('Skill guidance differs from template; run python3 scripts/sync_skill_guidance.py --write:\n' + '\n'.join(stale))
    print('Skill guidance and product lookup copies match their templates.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--write', action='store_true', help='sync copies; default only checks')
    sync(parser.parse_args().write)
