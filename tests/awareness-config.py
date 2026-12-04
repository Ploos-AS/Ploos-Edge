"""Assert security and manifest alignment in the rendered test configurations."""
import json
import re
import sys
from pathlib import Path

sandbox = Path(sys.argv[1])
manifest = json.loads((sandbox / "manifest.json").read_text())["manifest"]
edge = json.loads((sandbox / "edge.json").read_text())
app = json.loads((sandbox / "app.json").read_text())
egress = json.loads((sandbox / "egress.json").read_text())

assert set(edge["services"]) == {"caddy", "homepage", "uptime-kuma"}
assert set(app["services"]) == {image["service"] for image in manifest["images"]}
assert set(edge["services"]["caddy"]["networks"]) == {"homepage", "monitor", "awareness-ingress"}
assert edge["networks"]["awareness-ingress"]["internal"]
assert app["networks"]["frontend"]["external"]
assert app["networks"]["frontend"]["name"] == edge["networks"]["awareness-ingress"]["name"]

network_membership = {
    "glance": {"frontend", "observations"},
    "freshrss": {"frontend", "observations"},
    "rss-bridge": {"observations"},
    "rsshub": {"observations", "cache"},
    "redis": {"cache"},
}
def canonical_image(ref):
    name, sep, digest = ref.partition("@")
    if "/" not in name:
        name = "docker.io/library/" + name
    elif "." not in name.split("/", 1)[0]:
        name = "docker.io/" + name
    return name + sep + digest


caddyfile = (sandbox / "proxy/Caddyfile").read_text()
routes = re.findall(
    r"https://([a-z]+)[.][{][$]PLOOS_HOSTNAME[}]:8443 [{]\s+"
    r"tls internal\s+import awareness_access\s+reverse_proxy ([a-z]+):(\d+)",
    caddyfile,
)
assert set(routes) == {(r["host"], r["service"], str(r["port"])) for r in manifest["routes"]}
assert all(route["pathPrefix"] == "/" for route in manifest["routes"])

for pin in manifest["images"]:
    name = pin["service"]
    service = app["services"][name]
    assert canonical_image(service["image"]) == pin["reference"], name
    assert service["platform"] == "linux/amd64" and service["pull_policy"] == "never", name
    assert not service.get("ports") and not service.get("privileged") and not service.get("network_mode"), name
    assert "no-new-privileges:true" in service["security_opt"], name
    assert all("docker.sock" not in str(mount) for mount in service.get("volumes", [])), name
    assert set(service["networks"]) == network_membership[name], name
    expected_egress = {name + "-egress"} if name in {"glance", "freshrss"} else set()
    assert set(egress["services"][name]["networks"]) == network_membership[name] | expected_egress, name

data_mounts = {x["source"]: x["target"] for x in app["services"]["freshrss"]["volumes"]}
for dataset in manifest["persistentData"]:
    path = dataset["path"]
    assert data_mounts[str(sandbox / "awareness" / path)] == "/var/www/FreshRSS/" + path.split("/")[-1]
