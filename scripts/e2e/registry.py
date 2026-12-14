#!/usr/bin/env python3
"""Private pull-only OCI registry built from the run's actual application image.

Two manifests share real layers and differ in their image environment. Mutable
tags and provider faults are controlled by files in this disposable server only.
"""
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import sys
import tarfile

root = Path(sys.argv[1])
blobs = {}
with tarfile.open(root / "todo.oci.tar") as archive:
    for member in archive:
        if member.isfile() and member.name.startswith("blobs/sha256/"):
            blobs["sha256:" + member.name.rsplit("/", 1)[1]] = archive.extractfile(member).read()
    index = json.load(archive.extractfile("index.json"))
manifest = json.loads(blobs[index["manifests"][0]["digest"]])
while "manifests" in manifest:
    manifest = json.loads(blobs[manifest["manifests"][0]["digest"]])


def store(value):
    body = json.dumps(value, separators=(",", ":")).encode()
    digest = "sha256:" + hashlib.sha256(body).hexdigest()
    blobs[digest] = body
    return digest, len(body)


tags = {}
for version in ("a", "b", "wrong-architecture"):
    configuration = json.loads(blobs[manifest["config"]["digest"]])
    environment = configuration.setdefault("config", {}).get("Env", [])
    configuration["config"]["Env"] = [v for v in environment if not v.startswith("E2E_RELEASE=")] + ["E2E_RELEASE=registry-" + version]
    if version == "wrong-architecture":
        configuration["architecture"] = "arm64"
    digest, size = store(configuration)
    candidate = json.loads(json.dumps(manifest))
    candidate["config"].update(digest=digest, size=size)
    tags[version] = store(candidate)[0]
(root / "digests.json").write_text(json.dumps(tags))


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_HEAD(self):
        self.respond(False)

    def do_GET(self):
        self.respond(True)

    def respond(self, body):
        mode = (root / "mode").read_text().strip()
        if mode in ("401", "500"):
            self.send_error(int(mode))
            return
        path = self.path.split("?", 1)[0]
        digest = None
        mime = "application/octet-stream"
        if path in ("/v2/", "/v2"):
            payload = b"{}"
            mime = "application/json"
        elif path.startswith("/v2/todo/manifests/"):
            reference = path.rsplit("/", 1)[1]
            if reference == "candidate":
                reference = (root / "selected").read_text().strip()
            digest = tags.get(reference, reference)
            if digest not in blobs:
                self.send_error(404)
                return
            payload = blobs[digest]
            mime = json.loads(payload).get("mediaType", "application/vnd.oci.image.manifest.v1+json")
        elif path.startswith("/v2/todo/blobs/"):
            digest = path.rsplit("/", 1)[1]
            if digest not in blobs:
                self.send_error(404)
                return
            payload = blobs[digest]
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Docker-Distribution-Api-Version", "registry/2.0")
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(payload)))
        if digest:
            self.send_header("Docker-Content-Digest", digest)
        self.end_headers()
        if body:
            self.wfile.write(payload)


ThreadingHTTPServer(("0.0.0.0", 5000), Handler).serve_forever()
