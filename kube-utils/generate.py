import os
import subprocess
from base64 import b64encode
from contextlib import contextmanager
from functools import lru_cache
from pathlib import Path
from tempfile import NamedTemporaryFile

from kubernetes import client
from kubernetes import config
from kubernetes.client.models import V1Secret
from kubernetes.client.models import V1ObjectMeta


DNSIMPLE_CONF_FILE = """\
dns_dnsimple_token = {}
"""

LETSENCRYPT_DIR = Path('/etc/letsencrypt/')
CRD_VERSION = os.getenv("CRD_VERSION", "v1alpha1")
CRD_PLURAL = os.getenv("CRD_PLURAL", "certificates")
SECRET_PREFIX = os.getenv("SECRET_PREFIX", "cert-")


def certificate_domain(cert: str) -> str:
    return f"{cert}.{os.environ['CERT_DOMAIN']}"


@lru_cache
def k8s_client():
    config.load_incluster_config()
    return client.CoreV1Api()


@lru_cache
def k8s_custom_objects_client():
    config.load_incluster_config()
    return client.CustomObjectsApi()


@contextmanager
def dnsimple_config():
    contents = DNSIMPLE_CONF_FILE.format(os.environ["DNSIMPLE_TOKEN"])
    with NamedTemporaryFile() as config_file:
        config_file.write(contents.encode())
        config_file.flush()
        yield config_file.name


def get_cert_secret_name(cert: str) -> str:
    return f"{SECRET_PREFIX}{cert}"


def get_secrets_for_cert(cert: str) -> list[V1Secret]:
    client = k8s_client()
    cert_secret_name = get_cert_secret_name(cert)
    secret_list = client.list_secret_for_all_namespaces(
        field_selector=f"metadata.name={cert_secret_name},type=kubernetes.io/tls",
        label_selector="app.kubernetes.io/part-of=certbot,app.kubernetes.io/name=certbot",
    )
    return secret_list.items


def certbot_get_cert(cert: str, config_file: str) -> None:
    print(f"Running certbot for {cert} cert")
    subprocess.run(
        (
            'certbot',
            'certonly',
            '--agree-tos',
            '--non-interactive',
            '-m', os.environ["LETSENCRYPT_EMAIL"],
            '--keep-until-expiring',
            '--dns-dnsimple',
            '--dns-dnsimple-credentials', config_file,
            '-d', certificate_domain(cert),
        ),
        check=True,
    )


def build_cert_secret(cert: str) -> dict[str, str]:
    base_path = LETSENCRYPT_DIR / 'live' / certificate_domain(cert)

    with (base_path / 'privkey.pem').open('r+b') as f:
        key = b64encode(f.read()).decode()

    with (base_path / 'fullchain.pem').open('r+b') as f:
        cert = b64encode(f.read()).decode()

    return {
        "tls.crt": cert,
        "tls.key": key,
    }


def update_cert_in_k8s(cert: str, namespaces_list: list[str]) -> None:
    client = k8s_client()
    cert_data = build_cert_secret(cert)

    namespaces = set(namespaces_list)
    secrets = {secret.metadata.namespace: secret for secret in get_secrets_for_cert(cert)}
    existing_namespaces = set(secrets.keys())

    for namespace in namespaces - existing_namespaces:
        print(f'Creating secret in {namespace} for {cert}')
        secret = V1Secret(
            api_version="v1",
            kind="Secret",
            metadata=V1ObjectMeta(
                labels={
                    "app.kubernetes.io/component": "certbot",
                    "app.kubernetes.io/name": "certbot",
                    "app.kubernetes.io/part-of": "certbot",
                },
                name=get_cert_secret_name(cert),
                namespace=namespace,
            ),
            data=cert_data,
            type="kubernetes.io/tls",
        )
        client.create_namespaced_secret(namespace, secret)

    for namespace in namespaces & existing_namespaces:
        print(f'Updating secret in {namespace} for {cert}')
        secret = secrets[namespace]
        client.patch_namespaced_secret(
            secret.metadata.name,
            namespace,
            V1Secret(data=cert_data),
        )

    for namespace in existing_namespaces - namespaces:
        print(f'Deleting secret in {namespace} for {cert}')
        secret = secrets[namespace]
        client.delete_namespaced_secret(secret.metadata.name, namespace)


def update_k8s_cert(cert, namespaces, config_file):
    certbot_get_cert(cert, config_file)
    update_cert_in_k8s(cert, namespaces)


def list_certificates() -> dict[str, list[str]]:
    api = k8s_custom_objects_client()
    certs: dict[str, list[str]] = {}
    response = api.list_cluster_custom_object(
        group=os.environ["CRD_GROUP"],
        version=CRD_VERSION,
        plural=CRD_PLURAL,
    )
    for item in response.get("items", []):
        name = item["metadata"]["name"]
        namespace = item["metadata"].get("namespace")
        if not namespace:
            print(f"Skipping certificate {name}: no namespace found")
            continue
        certs.setdefault(name, []).append(namespace)
    return certs


def main() -> None:
    for name in ("CRD_GROUP", "CERT_DOMAIN", "DNSIMPLE_TOKEN", "LETSENCRYPT_EMAIL"):
        if not os.getenv(name):
            raise RuntimeError(f"Missing required environment variable: {name}")
    certs_config = list_certificates()
    failures = []
    with dnsimple_config() as config_file:
        for cert, namespaces in certs_config.items():
            print(f"Updating {cert} in {','.join(namespaces)}")
            try:
                update_k8s_cert(cert, namespaces, config_file)
            except Exception as exc:
                print(f"Failed to update {cert}: {exc}")
                failures.append(cert)
    if failures:
        raise RuntimeError(f"Failed to update certificates: {', '.join(failures)}")


if __name__ == "__main__":
    main()
