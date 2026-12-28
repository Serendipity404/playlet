#ifdef PLAYLET_JNI
#include <jni.h>
#include "_cgo_export.h"

JNIEXPORT jboolean JNICALL Java_app_playlet_playlet_DownloadService_busy(JNIEnv *env, jobject service) {
    (void)env;
    (void)service;
    return PlayletDownloadsBusy() ? JNI_TRUE : JNI_FALSE;
}
#endif
