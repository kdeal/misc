#!/usr/bin/env python3
# /// script
# dependencies = ["kubernetes", "requests"]
# ///
import argparse
import os
from contextlib import contextmanager
from ipaddress import ip_address
from typing import Iterable
from urllib.parse import quote, urlsplit

import requests

from kubernetes import client
from kubernetes import config


PIHOLE_API_KEY_ENV = "PIHOLE_API_KEY"
PIHOLE_BASE_URL_ENV = "PIHOLE_BASE_URL"

CRD_VERSION = os.getenv("CRD_VERSION", "v1alpha1")
CRD_PLURAL = os.getenv("CRD_PLURAL", "dnsentries")

DNS_HOSTS_ELEMENT = "dns/hosts"
DNS_CNAME_ELEMENT = "dns/cnameRecords"


def load_kube_client() -> client.CustomObjectsApi:
    config.load_incluster_config()
    return client.CustomObjectsApi()


def required_env(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        raise RuntimeError(f"Missing required environment variable: {name}")
    return value


def normalize_base_url(base_url: str) -> str:
    return base_url.rstrip("/")


@contextmanager
def pihole_session(base_url: str, password: str):
    if password and urlsplit(base_url).scheme != "https":
        raise ValueError("PIHOLE_BASE_URL must use HTTPS when a password is configured")
    url = f"{base_url}/api/auth"
    response = requests.post(url, json={"password": password}, timeout=30, allow_redirects=False)
    response.raise_for_status()
    session = response.json()["session"]
    if not session.get("valid"):
        raise RuntimeError("Pi-hole authentication failed")
    sid = session["sid"]
    try:
        yield sid
    finally:
        if sid:
            api_request("DELETE", url, sid)


def api_request(method: str, url: str, sid: str | None, *, payload: dict | None = None) -> dict:
    headers = {"accept": "application/json"}
    if sid:
        headers["X-FTL-SID"] = sid
    response = requests.request(
        method, url, headers=headers, json=payload, timeout=30, allow_redirects=False
    )
    if response.is_redirect:
        raise RuntimeError("Use the final Pi-hole URL without redirects")
    response.raise_for_status()
    if not response.text:
        return {}
    return response.json()


def fetch_config(base_url: str, sid: str | None, element: str) -> list[str]:
    encoded_element = quote(element, safe="")
    url = f"{base_url}/api/config/{encoded_element}"
    payload = api_request("GET", url, sid)
    config_value = payload.get("config", {}).get("dns", {})
    return list(config_value.get(element.split("/")[-1], []) or [])


def update_entry(base_url: str, sid: str | None, element: str, value: str, method: str) -> None:
    encoded_element = quote(element, safe="")
    encoded_value = quote(value, safe="")
    url = f"{base_url}/api/config/{encoded_element}/{encoded_value}"
    api_request(method, url, sid)


def sync_entries(
    base_url: str,
    sid: str | None,
    element: str,
    desired: Iterable[str],
    dry_run: bool = False,
) -> None:
    existing = set(fetch_config(base_url, sid, element))
    desired_set = set(desired)
    additions = desired_set - existing
    removals = existing - desired_set
    counts = f"{element}: {len(existing)} in Pi-hole, {len(desired_set)} desired"
    if not additions and not removals:
        print(f"{counts}, no changes needed")
        return
    print(f"{counts}, {len(additions)} to add, {len(removals)} to remove")
    add_action = "Would add" if dry_run else "Adding"
    remove_action = "Would remove" if dry_run else "Removing"

    # Pi-hole rejects duplicate aliases. Replace CNAMEs in one configuration
    # update so a changed target never coexists with its previous value.
    replace_cnames = element == DNS_CNAME_ELEMENT
    for value in sorted(additions):
        print(f"{add_action} {element}: {value}")
        if not dry_run and not replace_cnames:
            update_entry(base_url, sid, element, value, "PUT")

    for value in sorted(removals):
        print(f"{remove_action} {element}: {value}")
        if not dry_run and not replace_cnames:
            update_entry(base_url, sid, element, value, "DELETE")

    if replace_cnames and not dry_run:
        api_request(
            "PATCH", f"{base_url}/api/config", sid,
            payload={"config": {"dns": {"cnameRecords": sorted(desired_set)}}},
        )


def extract_dns_entries(items: list[dict]) -> tuple[list[str], list[str]]:
    hosts: list[str] = []
    cnames: list[str] = []
    for item in items:
        spec = item.get("spec", {})
        host = spec.get("host")
        target = spec.get("target")
        record_type = (spec.get("type") or "").upper()
        if not all(isinstance(v, str) and v.strip() for v in (host, target)) or record_type not in ("A", "CNAME"):
            name = item.get("metadata", {}).get("name", "<unknown>")
            raise ValueError(f"Invalid DnsEntry {name}, aborting sync")
        match record_type:
            case "A":
                try:
                    ip_address(target)
                except ValueError as exc:
                    name = item.get("metadata", {}).get("name", "<unknown>")
                    raise ValueError(f"Invalid IP address in DnsEntry {name}, aborting sync") from exc
                hosts.append(f"{target} {host}")
            case "CNAME":
                cnames.append(f"{host},{target}")
    return hosts, cnames


def list_custom_objects(api: client.CustomObjectsApi) -> list[dict]:
    response = api.list_cluster_custom_object(
        group=required_env("CRD_GROUP"),
        version=CRD_VERSION,
        plural=CRD_PLURAL,
    )
    return list(response["items"])


def main() -> None:
    parser = argparse.ArgumentParser(description="Sync Kubernetes DNS entries to Pi-hole.")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Print planned additions and removals without changing Pi-hole.",
    )
    args = parser.parse_args()
    mode = "dry run" if args.dry_run else "apply"
    print(f"Starting Pi-hole sync ({mode})")

    password = os.environ.get(PIHOLE_API_KEY_ENV, "")
    base_url = normalize_base_url(required_env(PIHOLE_BASE_URL_ENV))

    api = load_kube_client()
    items = list_custom_objects(api)
    hosts, cnames = extract_dns_entries(items)

    with pihole_session(base_url, password) as sid:
        sync_entries(base_url, sid, DNS_HOSTS_ELEMENT, hosts, dry_run=args.dry_run)
        sync_entries(base_url, sid, DNS_CNAME_ELEMENT, cnames, dry_run=args.dry_run)
    print(f"Pi-hole sync complete ({mode})")


if __name__ == "__main__":
    main()
