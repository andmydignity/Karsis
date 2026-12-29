
#ifndef KARSIS_DEF_IMVIEW_ui8
#define KARSIS_DEF_IMVIEW_ui8
typedef struct KARSIS_IMVIEW_ui8 { const uint8_t *data; size_t len; } KARSIS_IMVIEW_ui8;
#endif
#ifndef KARSIS_DEF_IMVIEW_char
#define KARSIS_DEF_IMVIEW_char
typedef struct KARSIS_IMVIEW_char { const uint8_t *data; size_t len; } KARSIS_IMVIEW_char;
#endif
#ifndef KARSIS_LIB_HELPERS_DEFINED
#define KARSIS_LIB_HELPERS_DEFINED
static inline KARSIS_IMVIEW_ui8 KARSIS_AS_BYTES_VIEW(KARSIS_IMVIEW_char v) {
#ifdef __cplusplus
    return KARSIS_IMVIEW_ui8{v.data, v.len};
#else
    return (KARSIS_IMVIEW_ui8){.data = v.data, .len = v.len};
#endif
}
static inline KARSIS_IMVIEW_char KARSIS_AS_CHAR_VIEW(KARSIS_IMVIEW_ui8 v) {
#ifdef __cplusplus
    return KARSIS_IMVIEW_char{v.data, v.len};
#else
    return (KARSIS_IMVIEW_char){.data = v.data, .len = v.len};
#endif
}
#endif
#ifdef __cplusplus
#define KARSIS_STR_VIEW(lit) (KARSIS_IMVIEW_char{reinterpret_cast<const uint8_t*>("" lit ""), sizeof("" lit "") - 1})
#define KARSIS_OPT_NONE(T)   (KARSIS_OPT_##T{})
#define KARSIS_OPT_SOME(T, v) (KARSIS_OPT_##T{(v), 1})
#else
#define KARSIS_STR_VIEW(lit) ((KARSIS_IMVIEW_char){.data = (const uint8_t*)("" lit ""), .len = sizeof("" lit "") - 1})
#if defined(__STDC_VERSION__) && __STDC_VERSION__ >= 202311L
#define KARSIS_OPT_NONE(T)   ((KARSIS_OPT_##T){})
#else
#define KARSIS_OPT_NONE(T)   ((KARSIS_OPT_##T){0})
#endif
#define KARSIS_OPT_SOME(T, v) ((KARSIS_OPT_##T){.value = (v), .valid = 1})
#endif

#ifdef __cplusplus
}
#endif
#endif /* {GUARD} */
