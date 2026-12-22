#!/usr/bin/env python3
# /// script
# dependencies = ["kubernetes", "requests"]
# ///
import argparse
import os
from typing import Iterable
from urllib.parse import quote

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


def api_headers(api_key: str) -> dict[str, str]:
    return {
        "accept": "application/json",
        "X-FTL-API-KEY": api_key,
    }


def api_request(method: str, url: str, api_key: str) -> dict:
    response = requests.request(method, url, headers=api_headers(api_key), timeout=30)
    response.raise_for_status()
    if not response.text:
        return {}
    return response.json()


def fetch_config(base_url: str, api_key: str, element: str) -> list[str]:
    encoded_element = quote(element, safe="")
    url = f"{base_url}/api/config/{encoded_element}"
    payload = api_request("GET", url, api_key)
    config_value = payload.get("config", {}).get("dns", {})
    return list(config_value.get(element.split("/")[-1], []) or [])


def update_entry(base_url: str, api_key: str, element: str, value: str, method: str) -> None:
    encoded_element = quote(element, safe="")
    encoded_value = quote(value, safe="")
    url = f"{base_url}/api/config/{encoded_element}/{encoded_value}"
    api_request(method, url, api_key)


def sync_entries(
    base_url: str,
    api_key: str,
    element: str,
    desired: Iterable[str],
    dry_run: bool = False,
) -> None:
    existing = set(fetch_config(base_url, api_key, element))
    desired_set = set(desired)
    add_action = "Would add" if dry_run else "Adding"
    remove_action = "Would remove" if dry_run else "Removing"

    for value in sorted(desired_set - existing):
        print(f"{add_action} {element}: {value}")
        if not dry_run:
            update_entry(base_url, api_key, element, value, "PUT")

    for value in sorted(existing - desired_set):
        print(f"{remove_action} {element}: {value}")
        if not dry_run:
            update_entry(base_url, api_key, element, value, "DELETE")


def extract_dns_entries(items: list[dict]) -> tuple[list[str], list[str]]:
    hosts: list[str] = []
    cnames: list[str] = []
    for item in items:
        spec = item.get("spec", {})
        host = spec.get("host")
        target = spec.get("target")
        record_type = (spec.get("type") or "").upper()
        if not host or not target or not record_type:
            continue
        match record_type:
            case "A":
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
    return list(response.get("items", []))


def main() -> None:
    parser = argparse.ArgumentParser(description="Sync Kubernetes DNS entries to Pi-hole.")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Print planned additions and removals without changing Pi-hole.",
    )
    args = parser.parse_args()

    api_key = required_env(PIHOLE_API_KEY_ENV)
    base_url = normalize_base_url(required_env(PIHOLE_BASE_URL_ENV))

    api = load_kube_client()
    items = list_custom_objects(api)
    hosts, cnames = extract_dns_entries(items)

    sync_entries(base_url, api_key, DNS_HOSTS_ELEMENT, hosts, dry_run=args.dry_run)
    sync_entries(base_url, api_key, DNS_CNAME_ELEMENT, cnames, dry_run=args.dry_run)


if __name__ == "__main__":
    main()
