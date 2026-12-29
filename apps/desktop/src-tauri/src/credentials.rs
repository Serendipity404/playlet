use crate::native;
use keyring::{Entry, Error};
use serde_json::{json, Map, Value};
use sha2::{Digest, Sha256};
use std::{path::Path, sync::Mutex};

static ACCESS: Mutex<()> = Mutex::new(());

fn entry(identifier: &str, app_data: &Path) -> keyring::Result<Entry> {
    let data_scope = Sha256::digest(app_data.as_os_str().as_encoded_bytes());
    Entry::new(identifier, &format!("login-{data_scope:x}"))
}

fn clear(entry: &Entry) -> keyring::Result<()> {
    match entry.delete_credential() {
        Err(Error::NoEntry) => Ok(()),
        result => result,
    }
}

pub fn dispatch(
    mut request: Map<String, Value>,
    app_data: &Path,
    resources: &Path,
    identifier: &str,
) -> Result<Value, String> {
    let call = |request| native::dispatch(request, app_data, resources);
    let action = request.get("action").and_then(Value::as_str).unwrap_or("");
    if !matches!(action, "login" | "register" | "restoreSession" | "logout") {
        return call(request);
    }
    let _access = ACCESS.lock().map_err(|_| "无法访问本机登录状态")?;
    let vault = entry(identifier, app_data);
    if action == "restoreSession" {
        let credential = match vault.as_ref().ok().map(Entry::get_password) {
            Some(Ok(credential)) => credential,
            Some(Err(Error::NoEntry)) => return Ok(json!({ "ok": true, "data": null })),
            _ => {
                return Ok(json!({
                    "ok": false,
                    "code": "credential_storage",
                    "error": "无法读取系统凭证库，请解锁后重试。"
                }))
            }
        };
        request.insert("credential".into(), Value::String(credential));
        let response = call(request)?;
        if response["code"] == "session_invalid" {
            // The core has already invalidated the credential. A locked vault can
            // be cleaned up once it is available again.
            if let Ok(vault) = vault {
                let _ = clear(&vault);
            }
            return Ok(json!({ "ok": true, "data": null }));
        }
        return Ok(response);
    }

    request.insert("remember".into(), Value::Bool(true));
    let mut response = call(request)?;
    if let Some(data) = response.get_mut("data").and_then(Value::as_object_mut) {
        if let Some(token) = data.remove("credential") {
            let saved = token.as_str().is_some_and(|token| {
                vault
                    .as_ref()
                    .is_ok_and(|vault| vault.set_password(token).is_ok())
            });
            if !saved {
                data.insert(
                    "credentialWarning".into(),
                    json!("本次已登录。系统凭证库不可用，重新打开应用时需要登录。"),
                );
            }
        } else if data.get("credentialRevoked") == Some(&Value::Bool(true)) {
            if !vault.as_ref().is_ok_and(|vault| clear(vault).is_ok()) {
                data.insert(
                    "credentialWarning".into(),
                    json!("已退出登录。系统凭证库暂时不可用。"),
                );
            }
        }
    }
    Ok(response)
}
