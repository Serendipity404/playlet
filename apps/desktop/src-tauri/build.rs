fn main() {
    let manifest = tauri_build::AppManifest::new().commands(&[
        "core_request",
        "open_hongguo",
        "open_project_page",
        "source_verify_open",
        "source_verify_capture",
        "source_verify_close",
    ]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest))
        .expect("failed to configure Playlet desktop");
}
