import os
import subprocess
import unittest
from io import StringIO
from unittest.mock import Mock, patch

import generate
import pihole_generate as dns


class PiHoleTests(unittest.TestCase):
    @patch("sys.argv", ["pihole_generate.py", "--dry-run"])
    @patch.dict(os.environ, PIHOLE_BASE_URL="https://dns", CRD_GROUP="test")
    @patch.object(dns, "pihole_session")
    @patch.object(dns, "load_kube_client")
    @patch.object(dns, "fetch_config")
    @patch("sys.stdout", new_callable=StringIO)
    def test_no_drift_logs_both_lists_and_completion(self, output, fetch, client, session):
        client.return_value.list_cluster_custom_object.return_value = {"items": [
            {"spec": {"type": "A", "host": "web", "target": "192.0.2.1"}},
        ]}
        fetch.side_effect = [["192.0.2.1 web"], []]
        dns.main()
        self.assertEqual(output.getvalue().splitlines(), [
            "Starting Pi-hole sync (dry run)",
            "dns/hosts: 1 in Pi-hole, 1 desired, no changes needed",
            "dns/cnameRecords: 0 in Pi-hole, 0 desired, no changes needed",
            "Pi-hole sync complete (dry run)",
        ])

    @patch.object(dns.requests, "request")
    @patch.object(dns.requests, "post")
    def test_dry_run_logs_in_and_out_without_changing_records(self, post, request):
        post.return_value.json.return_value = {"session": {"valid": True, "sid": "test"}}
        request.return_value.is_redirect = False
        request.return_value.json.return_value = {"config": {"dns": {"hosts": ["old"]}}}
        with dns.pihole_session("https://dns", "password") as sid:
            dns.sync_entries("https://dns", sid, dns.DNS_HOSTS_ELEMENT, ["new"], dry_run=True)
        self.assertEqual(post.call_args.args, ("https://dns/api/auth",))
        self.assertEqual(post.call_args.kwargs["json"], {"password": "password"})
        read, logout = request.call_args_list
        self.assertEqual(read.args[0], "GET")
        self.assertEqual(logout.args, ("DELETE", "https://dns/api/auth"))
        for call in (read, logout):
            self.assertEqual(call.kwargs["headers"]["X-FTL-SID"], "test")

    @patch.object(dns.requests, "request")
    @patch.object(dns.requests, "post")
    def test_logout_on_error(self, post, request):
        post.return_value.json.return_value = {"session": {"valid": True, "sid": "test"}}
        request.side_effect = [TimeoutError, Mock(text="", is_redirect=False)]
        with self.assertRaises(TimeoutError), dns.pihole_session("https://dns", "pw") as sid:
            dns.fetch_config("https://dns", sid, dns.DNS_HOSTS_ELEMENT)
        self.assertEqual(request.call_args.args, ("DELETE", "https://dns/api/auth"))

    @patch.object(dns.requests, "request")
    @patch.object(dns.requests, "post")
    def test_passwordless(self, post, request):
        post.return_value.json.return_value = {"session": {"valid": True, "sid": None}}
        request.return_value.is_redirect = False
        with dns.pihole_session("https://dns", "") as sid:
            dns.api_request("GET", "https://dns/api/config", sid)
        request.assert_called_once()
        self.assertNotIn("X-FTL-SID", request.call_args.kwargs["headers"])

    @patch.object(dns, "api_request")
    @patch.object(dns, "fetch_config", return_value=["web,old.example.org", "keep,example.org"])
    def test_cname_replacement_uses_one_patch(self, fetch, request):
        desired = ["web,new.example.org", "keep,example.org"]
        args = ("https://dns", "sid", dns.DNS_CNAME_ELEMENT, desired)
        dns.sync_entries(*args, dry_run=True)
        request.assert_not_called()
        dns.sync_entries(*args)
        request.assert_called_once_with(
            "PATCH", "https://dns/api/config", "sid",
            payload={"config": {"dns": {"cnameRecords": sorted(desired)}}},
        )
        fetch.return_value = desired
        dns.sync_entries(*args)
        request.assert_called_once()

    @patch.object(dns.requests, "post")
    def test_reject_password_over_http_before_login(self, post):
        with self.assertRaisesRegex(ValueError, "HTTPS"):
            with dns.pihole_session("http://dns", "pw"):
                self.fail("unexpected login")
        post.assert_not_called()

    @patch.object(dns, "load_kube_client")
    @patch.object(dns.requests, "post")
    @patch.dict(os.environ, PIHOLE_BASE_URL="https://dns", CRD_GROUP="test")
    @patch("sys.argv", ["pihole_generate.py"])
    def test_invalid_address_aborts_before_login(self, post, client):
        client.return_value.list_cluster_custom_object.return_value = {"items": [
            {"spec": {"type": "A", "host": "valid", "target": "192.0.2.1"}},
            {"spec": {"type": "A", "host": "broken", "target": "bad-ip"}},
        ]}
        with self.assertRaisesRegex(ValueError, "Invalid IP address"):
            dns.main()
        post.assert_not_called()

    def test_incomplete_entry_aborts_entire_batch(self):
        valid = {"spec": {"host": "web", "target": "192.0.2.1", "type": "A"}}
        for invalid in [{}, {"spec": {"host": "web", "type": "A"}}, {"spec": {**valid["spec"], "host": ""}}]:
            with self.assertRaises(ValueError):
                dns.extract_dns_entries([valid, invalid])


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
