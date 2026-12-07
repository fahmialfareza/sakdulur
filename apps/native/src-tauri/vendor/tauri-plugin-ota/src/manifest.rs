//! The update manifest the server returns for Tauri apps (written by
//! `ota publish --kind tauri`), and its signature check.

use base64::Engine;
use rsa::pkcs1v15::{Signature, VerifyingKey};
use rsa::pkcs8::DecodePublicKey;
use rsa::signature::Verifier;
use rsa::PublicKey;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Manifest {
    pub id: String,
    pub created_at: String,
    pub runtime_version: String,
    pub files: Vec<ManifestFile>,
    /// Inline `<script>` CSP hashes per HTML path (`'sha256-…'`), for apps
    /// with a CSP; Tauri computes the same at build time for bundled pages.
    #[serde(default)]
    pub csp: BTreeMap<String, Vec<String>>,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
pub struct ManifestFile {
    /// Path inside the frontend dist, `/`-separated, no leading `/`.
    pub path: String,
    /// sha256, base64url without padding.
    pub hash: String,
    pub size: u64,
    pub url: String,
}

#[derive(Debug)]
pub enum Error {
    Signature(String),
    Invalid(String),
}

impl std::fmt::Display for Error {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Error::Signature(m) => write!(f, "signature: {m}"),
            Error::Invalid(m) => write!(f, "invalid manifest: {m}"),
        }
    }
}

pub fn sha256_base64url(data: &[u8]) -> String {
    base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(Sha256::digest(data))
}

/// Checks the `expo-signature` header (`sig="…", keyid="…", alg="…"`) over
/// the exact body bytes, with the app's compiled-in public key.
pub fn verify_signature(
    body: &[u8],
    header: Option<&str>,
    public_key_pem: &str,
    key_id: &str,
) -> Result<(), Error> {
    let header = header.ok_or_else(|| Error::Signature("missing expo-signature header".into()))?;
    let fields = parse_sfv_dictionary(header);
    let sig = fields
        .get("sig")
        .ok_or_else(|| Error::Signature("no sig field".into()))?;
    if let Some(found) = fields.get("keyid") {
        if found != key_id {
            return Err(Error::Signature(format!("unexpected keyid {found}")));
        }
    }
    let sig = base64::engine::general_purpose::STANDARD
        .decode(sig)
        .map_err(|e| Error::Signature(format!("bad base64: {e}")))?;
    let key = PublicKey::from_public_key_pem(public_key_pem.trim())
        .map_err(|e| Error::Signature(format!("bad public key: {e}")))?;
    let signature =
        Signature::try_from(sig.as_slice()).map_err(|e| Error::Signature(e.to_string()))?;
    VerifyingKey::<Sha256>::new(key)
        .verify(body, &signature)
        .map_err(|_| Error::Signature("does not match".into()))
}

/// Minimal RFC 8941 dictionary parser for `key="string"` members, which is
/// all the signature header uses.
fn parse_sfv_dictionary(input: &str) -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    for member in input.split(',') {
        let Some((k, v)) = member.split_once('=') else { continue };
        let v = v.trim();
        if v.len() >= 2 && v.starts_with('"') && v.ends_with('"') {
            out.insert(k.trim().to_string(), v[1..v.len() - 1].to_string());
        }
    }
    out
}

/// A path the asset resolver may serve: relative, `/`-separated, no `..`.
pub fn is_safe_path(path: &str) -> bool {
    !path.is_empty()
        && path.len() <= 1024
        && !path.starts_with('/')
        && !path.contains('\\')
        && !path.contains('\0')
        && path.split('/').all(|seg| !seg.is_empty() && seg != "." && seg != "..")
}

impl Manifest {
    pub fn parse(body: &[u8]) -> Result<Self, Error> {
        let m: Manifest =
            serde_json::from_slice(body).map_err(|e| Error::Invalid(e.to_string()))?;
        if m.id.is_empty() || m.id.len() > 64 || !m.id.chars().all(|c| c.is_ascii_hexdigit() || c == '-') {
            return Err(Error::Invalid("id".into()));
        }
        for f in &m.files {
            if !is_safe_path(&f.path) {
                return Err(Error::Invalid(format!("path {}", f.path)));
            }
            if f.hash.len() != 43 || !f.hash.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') {
                return Err(Error::Invalid(format!("hash of {}", f.path)));
            }
            if !f.url.starts_with("https://") {
                return Err(Error::Invalid(format!("url of {}", f.path)));
            }
        }
        Ok(m)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn safe_paths() {
        assert!(is_safe_path("index.html"));
        assert!(is_safe_path("assets/app-1.js"));
        for bad in ["", "/etc/passwd", "../x", "a/../b", "a//b", "a\\b", "./a"] {
            assert!(!is_safe_path(bad), "{bad}");
        }
    }

    #[test]
    fn sfv() {
        let m = parse_sfv_dictionary(r#"sig="abc+/=", keyid="main", alg="rsa-v1_5-sha256""#);
        assert_eq!(m["sig"], "abc+/=");
        assert_eq!(m["keyid"], "main");
    }

    #[test]
    fn hash() {
        assert_eq!(sha256_base64url(b"hello"), "LPJNul-wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ");
    }
}

#[cfg(test)]
mod signature_tests {
    use super::*;

    const PEM: &str = include_str!("../tests/fixtures/public.pem");
    const BODY: &[u8] = include_bytes!("../tests/fixtures/body.json");
    const SIG: &str = include_str!("../tests/fixtures/sig.b64");

    fn header(sig: &str, keyid: &str) -> String {
        format!(r#"sig="{sig}", keyid="{keyid}", alg="rsa-v1_5-sha256""#)
    }

    #[test]
    fn accepts_an_openssl_signature() {
        verify_signature(BODY, Some(&header(SIG, "main")), PEM, "main").unwrap();
    }

    #[test]
    fn rejects_tampering_wrong_key_id_and_missing_header() {
        let mut tampered = BODY.to_vec();
        tampered[2] ^= 1;
        assert!(verify_signature(&tampered, Some(&header(SIG, "main")), PEM, "main").is_err());
        assert!(verify_signature(BODY, Some(&header(SIG, "other")), PEM, "main").is_err());
        assert!(verify_signature(BODY, None, PEM, "main").is_err());
    }
}
