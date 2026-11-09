#!/bin/sh
# Regenerates the signed SAML fixtures with xmlsec1 (libxmlsec1, an
# independent XML-DSig implementation): brew install libxmlsec1.
# Each template carries empty Signature templates; xmlsec1 computes the
# exclusive-C14N digests and RSA signatures with idp-key.pem.
set -eu
cd "$(dirname "$0")"
# The signing key is not committed; a fresh key pair replaces the fixture
# certificate when it is missing.
if [ ! -f idp-key.pem ]; then
	openssl req -x509 -newkey rsa:2048 -sha256 -days 36500 -nodes \
		-subj "/CN=idp.fixture.test" -keyout idp-key.pem -out idp-cert.pem
fi
IDS="--id-attr:ID urn:oasis:names:tc:SAML:2.0:assertion:Assertion --id-attr:ID urn:oasis:names:tc:SAML:2.0:protocol:Response"
KEY="--lax-key-search --privkey-pem idp-key.pem,idp-cert.pem"
for t in templates/*.xml; do
	name=$(basename "$t")
	case "$name" in
	*both-signed*)
		# Inner (assertion) signature first: the response digest covers it.
		xmlsec1 --sign $IDS $KEY --node-xpath "//*[local-name()='Assertion']/*[local-name()='Signature']" --output "signed-tmp.xml" "$t"
		xmlsec1 --sign $IDS $KEY --node-xpath "/*/*[local-name()='Signature']" --output "$name" signed-tmp.xml
		rm -f signed-tmp.xml
		;;
	*)
		xmlsec1 --sign $IDS $KEY --output "$name" "$t"
		;;
	esac
	case "$name" in
	crlf-*)
		# libxml2 writes LF; restore CRLF line ends and literal whitespace in
		# an attribute value after signing. Both normalise away on parsing,
		# so the signature must still verify.
		perl -0pi -e 's/Given Name   \(first\)/Given\tName\n  (first)/; s/\n/\r\n/g' "$name"
		;;
	esac
	xmlsec1 --verify $IDS --lax-key-search --pubkey-cert-pem idp-cert.pem --enabled-reference-uris same-doc "$name" >/dev/null 2>&1 || { echo "verify failed: $name"; exit 1; }
done
echo "fixtures regenerated"
