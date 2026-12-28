use libloading::Library;
use serde_json::{Map, Value};
use std::{
    ffi::{c_char, CStr, CString},
    path::{Path, PathBuf},
    sync::OnceLock,
};

#[cfg(target_os = "linux")]
const LIBRARY: &str = "libplaylet.so";
#[cfg(target_os = "windows")]
const LIBRARY: &str = "playlet.dll";

const FAMILY: bool = cfg!(feature = "family");
const CHANNEL: &str = if FAMILY { "family" } else { "personal" };

type Request = unsafe extern "C" fn(*const c_char) -> *mut c_char;
type Free = unsafe extern "C" fn(*mut c_char);

struct Core {
    _library: Library,
    request: Request,
    free: Free,
}

// The Go runtime must stay loaded for the process lifetime. Reads and cancellations
// may enter it concurrently without holding a Rust lock across the FFI call.
static CORE: OnceLock<Result<Core, String>> = OnceLock::new();

fn library_path(resources: &Path) -> PathBuf {
    #[cfg(debug_assertions)]
    {
        let local = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("binaries")
            .join(LIBRARY);
        if local.is_file() {
            return local;
        }
    }
    resources.join("binaries").join(LIBRARY)
}

impl Core {
    fn load(path: &Path) -> Result<Self, String> {
        if !path.is_absolute() {
            return Err("Native library path must be absolute".into());
        }
        // SAFETY: Only a fixed application resource or debug build artifact is loaded.
        // The signatures match the Go bridge and the handle outlives both symbols.
        unsafe {
            let library = Library::new(path).map_err(|e| e.to_string())?;
            let request = *library
                .get::<Request>(b"PlayletRequest\0")
                .map_err(|e| e.to_string())?;
            let free = *library
                .get::<Free>(b"PlayletFree\0")
                .map_err(|e| e.to_string())?;
            Ok(Self {
                _library: library,
                request,
                free,
            })
        }
    }

    fn call(&self, request: Value) -> Result<Value, String> {
        let input = CString::new(request.to_string()).map_err(|e| e.to_string())?;
        // SAFETY: The input lives through the call. The bridge returns either null
        // or an owned C string. Copy it and release it before any fallible decoding.
        let bytes = unsafe {
            let output = (self.request)(input.as_ptr());
            if output.is_null() {
                return Err("Native core returned no response".into());
            }
            let bytes = CStr::from_ptr(output).to_bytes().to_owned();
            (self.free)(output);
            bytes
        };
        serde_json::from_slice(&bytes).map_err(|e| e.to_string())
    }
}

fn prepare(mut request: Map<String, Value>, app_data: &Path) -> Result<Value, String> {
    if request.keys().any(|key| key.eq_ignore_ascii_case("root")) {
        return Err("Only the desktop host can set the data directory".into());
    }
    if request.get("action").and_then(Value::as_str) == Some("initialize") {
        // The frontend flag is a consistency check. Go must report its own linked channel.
        if request.remove("family").and_then(|value| value.as_bool()) != Some(FAMILY) {
            return Err("前端与桌面应用渠道不匹配".into());
        }
        if !app_data.is_absolute() {
            return Err("Application data path must be absolute".into());
        }
        std::fs::create_dir_all(app_data).map_err(|e| e.to_string())?;
        let root = app_data.to_str().ok_or("Invalid application data path")?;
        request.insert("root".into(), Value::String(root.into()));
    }
    Ok(Value::Object(request))
}

pub fn dispatch(
    request: Map<String, Value>,
    app_data: &Path,
    resources: &Path,
) -> Result<Value, String> {
    let request = prepare(request, app_data)?;
    let core = CORE.get_or_init(|| Core::load(&library_path(resources)));
    let initializing = request["action"] == "initialize";
    let response = core.as_ref().map_err(Clone::clone)?.call(request)?;
    if initializing && response["ok"] == true && response["data"]["channel"] != CHANNEL {
        return Err("本地核心与桌面应用渠道不匹配".into());
    }
    Ok(response)
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn rejects_webview_roots_and_relative_host_paths() {
        let path = Path::new("relative");
        let mut request = Map::new();
        request.insert("action".into(), json!("initialize"));
        request.insert("family".into(), json!(FAMILY));
        assert!(prepare(request.clone(), path).is_err());
        request.insert("root".into(), json!("untrusted"));
        let data = tempfile::tempdir().unwrap();
        assert!(prepare(request, data.path()).is_err());
        assert!(Core::load(path).is_err());
    }

    #[test]
    fn rejects_mismatched_channel_before_initialization() {
        let data = tempfile::tempdir().unwrap();
        let request = json!({"action": "initialize", "family": !FAMILY});
        assert!(prepare(request.as_object().unwrap().clone(), data.path()).is_err());
        let valid = json!({"action": "initialize", "family": FAMILY});
        let prepared = prepare(valid.as_object().unwrap().clone(), data.path()).unwrap();
        assert!(prepared.get("family").is_none());
    }

    #[test]
    fn initializes_and_cancels_with_the_native_library() {
        let data = tempfile::tempdir().unwrap();
        let resources = Path::new(env!("CARGO_MANIFEST_DIR"));
        for request in [
            json!({"action": "initialize", "family": FAMILY, "session": ""}),
            json!({"action": "cancelRead", "readId": "test-read", "session": ""}),
        ] {
            let response =
                dispatch(request.as_object().unwrap().clone(), data.path(), resources).unwrap();
            assert_eq!(response["ok"], true, "{response}");
        }
    }
}
