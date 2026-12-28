#include <stdlib.h>
#if defined(_WIN32)
__declspec(dllexport)
#else
__attribute__((visibility("default")))
#endif
void PlayletFree(char *result) { free(result); }
