import os
import subprocess
import unittest
from unittest.mock import patch

import generate


class CertbotTests(unittest.TestCase):
    @patch.object(generate, "k8s_client")
    def test_selects_owned_tls_secrets(self, client):
        generate.get_secrets_for_cert("web")
        client.return_value.list_secret_for_all_namespaces.assert_called_once_with(
            field_selector=f"metadata.name={generate.SECRET_PREFIX}web,type=kubernetes.io/tls",
            label_selector="app.kubernetes.io/part-of=certbot,app.kubernetes.io/name=certbot",
        )

    @patch.dict(os.environ, CRD_GROUP="test", CERT_DOMAIN="example.org",
                LETSENCRYPT_EMAIL="test@example.org", DNSIMPLE_TOKEN="test")
    @patch.object(generate, "list_certificates", return_value={"bad": ["ns"], "good": ["ns"]})
    @patch.object(generate, "update_k8s_cert")
    def test_failure_does_not_skip_next_certificate(self, update, certificates):
        update.side_effect = [subprocess.CalledProcessError(1, "certbot"), None]
        with self.assertRaisesRegex(RuntimeError, "bad"):
            generate.main()
        self.assertEqual([call.args[0] for call in update.call_args_list], ["bad", "good"])
