#!/usr/bin/env python3
"""Review one prepared run or publish its approved bytes from a trusted local checkout."""

import argparse
import importlib.util
import io
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import zipfile


SPEC = importlib.util.spec_from_file_location("release_suite", Path(__file__).with_name("release-suite.py"))
SUITE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SUITE)
BASE, require, REPO = SUITE.BASE, SUITE.require, SUITE.REPOSITORY
ROOT = Path(__file__).resolve().parents[1]


def api(path, *args):
    return BASE.read_json(SUITE.run(["gh", "api", "--hostname", "github.com", f"repos/{REPO}/{path}", *args]))


def download(path, limit):
    # Actions serves an archive redirect with the default API media type.
    # Only the Release asset endpoint needs an explicit binary response.
    command = ["gh", "api", "--hostname", "github.com", f"repos/{REPO}/{path}"]
    if path.startswith("releases/assets/"):
        command.extend(["-H", "Accept: application/octet-stream"])
    with tempfile.TemporaryFile() as output:
        subprocess.run(command, stdout=output, check=True, timeout=300)
        require(output.tell() <= limit, "download exceeds size limit")
        output.seek(0)
        return output.read()


def provenance(run_id, source):
    require(re.fullmatch(r"[1-9][0-9]{0,19}", run_id), "invalid run ID")
    path = f"actions/runs/{run_id}"
    run = api(path)
    require(str(run["id"]) == run_id and run["repository"]["full_name"] == REPO
            and run["head_repository"]["full_name"] == REPO and run["path"] == SUITE.WORKFLOW
            and run["head_sha"] == source and run["head_branch"] == "master"
            and run["event"] == "workflow_dispatch" and run["status"] == "completed"
            and run["conclusion"] == "success", "expected a successful official preparation run")
    attempt = str(run["run_attempt"])
    require(re.fullmatch(r"[1-9][0-9]{0,19}", attempt), "invalid run attempt")
    name = "nb1-versioned-release-suite-" + attempt
    result = api(f"{path}/artifacts?name={name}")
    require(result["total_count"] == len(result["artifacts"]) == 1, "expected one suite artifact")
    artifact = result["artifacts"][0]
    require(artifact["name"] == name and artifact["expired"] is False and isinstance(artifact["digest"], str)
            and artifact["workflow_run"]["id"] == run["id"] and artifact["workflow_run"]["head_sha"] == source
            and type(artifact["id"]) is int and artifact["id"] > 0
            and 0 < artifact["size_in_bytes"] <= 6 * BASE.MAX_BYTES
            and re.fullmatch("sha256:[0-9a-f]{64}", artifact["digest"]), "invalid preparation artifact")
    return {"run_id": run_id, "run_attempt": attempt, "artifact_id": artifact["id"],
            "zip_bytes": artifact["size_in_bytes"], "zip_digest": artifact["digest"]}


def unpack(directory, origin, version):
    data = download(f"actions/artifacts/{origin['artifact_id']}/zip", origin["zip_bytes"])
    require(len(data) == origin["zip_bytes"] and "sha256:" + BASE.sha(data) == origin["zip_digest"],
            "artifact ZIP differs from the run")
    remaining = {"SHA256SUMS", "release.json"}
    for goos, arch in SUITE.TARGETS:
        remaining.update(SUITE.names(version, {"GOOS": goos, "GOARCH": arch}).values())
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        for item in archive.infolist():
            require(item.filename == item.orig_filename and item.filename in remaining
                    and not item.is_dir() and not item.flag_bits & 1
                    and stat.S_IFMT(item.external_attr >> 16) in {0, stat.S_IFREG}
                    and 0 < item.file_size <= BASE.MAX_BYTES, "unexpected suite member")
            remaining.remove(item.filename)
            with (directory / item.filename).open("xb") as output:
                output.write(archive.read(item))
    require(not remaining, "missing suite member")


def verify_upload(artifact_id, directory, version, source):
    """Exercise the actual Actions download path against the assembled files."""
    SUITE.identity(version, source)
    require(re.fullmatch(r"[1-9][0-9]{0,19}", artifact_id), "invalid artifact ID")
    artifact = api(f"actions/artifacts/{artifact_id}")
    require(str(artifact["id"]) == artifact_id and artifact["expired"] is False
            and 0 < artifact["size_in_bytes"] <= 6 * BASE.MAX_BYTES, "unexpected uploaded artifact")
    origin = {"artifact_id": artifact["id"], "zip_bytes": artifact["size_in_bytes"],
              "zip_digest": artifact["digest"]}
    with tempfile.TemporaryDirectory(prefix="nb1-upload-check-") as tmp:
        downloaded = Path(tmp)
        unpack(downloaded, origin, version)
        SUITE.verify_download(directory, downloaded)
        SUITE.verify_release(downloaded, version, source)
    return origin


def inventory(directory):
    assets = {}
    for path in sorted(directory.iterdir()):
        data = BASE.regular_bytes(path)
        assets[path.name] = {"bytes": len(data), "sha256": BASE.sha(data)}
    return assets


def review(directory, version, source, run_id):
    SUITE.identity(version, source)
    require(SUITE.git(ROOT, "rev-parse", "HEAD") == source
            and not SUITE.git(ROOT, "status", "--porcelain", "--untracked-files=all"), "use a clean exact checkout")
    require(SUITE.notes_version(ROOT) == version, "release notes version differs")
    comparison = api(f"compare/{source}...master", "--jq", "{status:.status}")
    require(comparison["status"] in {"ahead", "identical"}, "source is outside master")
    origin = provenance(run_id, source)
    unpack(directory, origin, version)
    manifest = SUITE.verify_release(directory, version, source, prepared=True)
    context = manifest["build_context"]
    require(all(context[k] == origin[k] for k in ("run_id", "run_attempt")), "suite is from a different run")
    title = "nb1 " + version
    notes = BASE.regular_bytes(ROOT / "packaging/release/notes.md", BASE.JSON_BYTES).decode("utf-8")
    return {"repository": REPO, "source": source, "version": version, "origin": origin,
            "workflow": SUITE.WORKFLOW, "workflow_sha256": BASE.sha(BASE.regular_bytes(ROOT / SUITE.WORKFLOW)),
            "title": title, "tag_message": title + "\n", "notes": notes, "assets": inventory(directory),
            "latest": True, "prerelease": False}


def check_tag(record, tag_object):
    version = record["version"]
    require(re.fullmatch("[0-9a-f]{40}", tag_object), "invalid annotated tag object")
    ref = api(f"git/ref/tags/{version}")
    require(ref["ref"] == "refs/tags/" + version and ref["object"]["type"] == "tag"
            and ref["object"]["sha"] == tag_object, "unexpected tag reference")
    tag = api(f"git/tags/{tag_object}")
    require(tag["sha"] == tag_object and tag["tag"] == version and tag["message"] == record["tag_message"]
            and tag["object"]["type"] == "commit" and tag["object"]["sha"] == record["source"],
            "tag annotation or commit differs")


def releases(version):
    # Include drafts visible to the authenticated operator, across every page.
    ids = SUITE.run(["gh", "api", "--hostname", "github.com", f"repos/{REPO}/releases?per_page=100",
                     "--paginate", "--jq", f'.[] | select(.tag_name == "{version}") | .id'])
    return [int(value) for value in ids.splitlines()]


def release_snapshot(record, release_id, draft):
    value = api(f"releases/{release_id}")
    require(value["id"] == release_id and value["tag_name"] == record["version"]
            and value["draft"] is draft and value["prerelease"] is False
            and value["name"] == record["title"] and value["body"] == record["notes"],
            "release metadata differs")
    remaining = dict(record["assets"])
    assets = {}
    for asset in value["assets"]:
        expected = remaining.pop(asset["name"], None)
        require(expected and asset["state"] == "uploaded" and asset["size"] == expected["bytes"],
                "uploaded inventory differs")
        digest = asset.get("digest")
        require(digest is None or digest == "sha256:" + expected["sha256"], "uploaded digest differs")
        assets[asset["name"]] = (asset["id"], digest)
    require(not remaining, "release assets missing")
    return value["html_url"], assets


def check_uploaded_bytes(record, assets):
    for name, (asset_id, _) in assets.items():
        expected = record["assets"][name]
        data = download(f"releases/assets/{asset_id}", expected["bytes"])
        require(len(data) == expected["bytes"] and BASE.sha(data) == expected["sha256"],
                "uploaded bytes differ")


def publish(directory, record, approved, tag_object):
    require(BASE.sha(BASE.json_bytes(record)) == approved, "review changed or approval digest differs")
    version = record["version"]
    require(not releases(version), "a release or draft already exists")
    origin = record["origin"]
    require(provenance(origin["run_id"], record["source"]) == origin, "preparation run changed")
    notes = directory.parent / "notes.md"
    with notes.open("xb") as output:
        output.write(record["notes"].encode("utf-8"))
    check_tag(record, tag_object)
    require(inventory(directory) == record["assets"], "local files changed after verification")
    draft_url = SUITE.run([
        "gh", "release", "create", version, "--repo", "github.com/" + REPO,
        "--verify-tag", "--draft", "--target", record["source"], "--title", record["title"],
        "--notes-file", notes, *(directory / name for name in record["assets"]),
    ], timeout=600)
    ids = releases(version)
    require(len(ids) == 1, "cannot identify a single new draft")
    release_id = ids[0]
    url, assets = release_snapshot(record, release_id, True)
    require(url == draft_url.strip(), "unexpected draft URL")
    check_uploaded_bytes(record, assets)
    require(releases(version) == [release_id], "draft identity changed")
    require(provenance(origin["run_id"], record["source"]) == origin, "preparation run changed")
    check_tag(record, tag_object)
    # Asset downloads can take minutes. Recheck the same draft and immutable
    # asset IDs after all other requests, immediately before changing visibility.
    require(release_snapshot(record, release_id, True) == (url, assets), "draft changed during verification")
    api(f"releases/{release_id}", "--method", "PATCH", "-F", "draft=false", "-f", "make_latest=true")
    check_tag(record, tag_object)
    url, assets = release_snapshot(record, release_id, False)
    check_uploaded_bytes(record, assets)
    require(api("releases/latest")["id"] == release_id, "unexpected latest release")
    return {"url": url, "release_id": release_id, "tag_object": tag_object, "review_sha256": approved}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="operation", required=True)
    verify = commands.add_parser("verify-upload", help="Compare the Actions archive with the assembled suite")
    verify.add_argument("--directory", type=Path, required=True)
    for field in ("artifact-id", "version", "source"):
        verify.add_argument("--" + field, required=True)
    for name in ("review", "publish"):
        command = commands.add_parser(name)
        for field in ("version", "source", "run-id"):
            command.add_argument("--" + field, required=True)
        if name == "publish":
            command.add_argument("--approved-sha256", required=True)
            command.add_argument("--tag-object", required=True)
    args = parser.parse_args()
    try:
        if args.operation == "verify-upload":
            origin = verify_upload(args.artifact_id, args.directory, args.version, args.source)
            sys.stdout.buffer.write(BASE.json_bytes(origin))
            return
        require(not os.environ.get("GITHUB_ACTIONS"), "run from a trusted local checkout")
        with tempfile.TemporaryDirectory(prefix="nb1-review-") as tmp:
            directory = Path(tmp) / "suite"
            directory.mkdir()
            record = review(directory, args.version, args.source, args.run_id)
            if args.operation == "publish":
                record = publish(directory, record, args.approved_sha256, args.tag_object)
            else:
                require(not releases(args.version), "a release or draft already exists")
                refs = api(f"git/matching-refs/tags/{args.version}")
                require(all(r["ref"] != "refs/tags/" + args.version for r in refs), "tag already exists")
                print("Review SHA-256", BASE.sha(BASE.json_bytes(record)), file=sys.stderr)
            sys.stdout.buffer.write(BASE.json_bytes(record))
    except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError, zipfile.BadZipFile) as error:
        parser.exit(1, "release review stopped: " + str(error) + "\n")


if __name__ == "__main__":
    main()
