KARSIS_STATIC_ASSERT(sizeof(int32_t) == 4, "int32_t must be 4 bytes");
KARSIS_STATIC_ASSERT(sizeof(uint8_t) == 1, "uint8_t must be 1 byte");
KARSIS_STATIC_ASSERT(sizeof(size_t) == 8, "amd64 size_t must be 8 bytes");
%svoid %s(void) {
    if (KARSIS_CT_EQ_ZERO_U64(KARSIS_SECRET_BARRIER_U64(0ULL)) != 1u || KARSIS_CT_EQ_ZERO_U64(KARSIS_SECRET_BARRIER_U64(1ULL)) != 0u) KARSIS_TRAP();
    if (KARSIS_CT_SELECT_U64(1u, KARSIS_SECRET_BARRIER_U64(0x11ULL), KARSIS_SECRET_BARRIER_U64(0x22ULL)) != 0x11ULL || KARSIS_CT_SELECT_U64(0u, KARSIS_SECRET_BARRIER_U64(0x11ULL), KARSIS_SECRET_BARRIER_U64(0x22ULL)) != 0x22ULL) KARSIS_TRAP();
    { uint8_t x8 = (uint8_t)KARSIS_SECRET_BARRIER_U32(0xABu);
      uint8_t rl0 = (uint8_t)((x8 << 0u) | (x8 >> ((8u - 0u) & 7u)));
      uint8_t rr0 = (uint8_t)((x8 >> 0u) | (x8 << ((8u - 0u) & 7u)));
      uint8_t rl1 = (uint8_t)((x8 << 1u) | (x8 >> 7u));
      uint8_t rr1 = (uint8_t)((x8 >> 1u) | (x8 << 7u));
      uint8_t rl7 = (uint8_t)((x8 << 7u) | (x8 >> 1u));
      uint8_t rr7 = (uint8_t)((x8 >> 7u) | (x8 << 1u));
      uint8_t rl8 = (uint8_t)((x8 << 3u) | (x8 >> 5u));
      uint8_t rr8 = (uint8_t)((x8 >> 3u) | (x8 << 5u));
      if (rl0 != 0xABu || rr0 != 0xABu || rl1 != 0x57u || rr1 != 0xD5u || rl7 != 0xD5u || rr7 != 0x57u || rl8 != 0x5Du || rr8 != 0x75u) KARSIS_TRAP(); }
    { uint16_t x16 = (uint16_t)KARSIS_SECRET_BARRIER_U32(0x1234u);
      uint16_t rl0 = (uint16_t)((x16 << 0u) | (x16 >> ((16u - 0u) & 15u)));
      uint16_t rr0 = (uint16_t)((x16 >> 0u) | (x16 << ((16u - 0u) & 15u)));
      uint16_t rl1 = (uint16_t)((x16 << 1u) | (x16 >> 15u));
      uint16_t rr1 = (uint16_t)((x16 >> 1u) | (x16 << 15u));
      uint16_t rl15 = (uint16_t)((x16 << 15u) | (x16 >> 1u));
      uint16_t rr15 = (uint16_t)((x16 >> 15u) | (x16 << 1u));
      uint16_t rl16 = (uint16_t)((x16 << 4u) | (x16 >> 12u));
      uint16_t rr16 = (uint16_t)((x16 >> 4u) | (x16 << 12u));
      if (rl0 != 0x1234u || rr0 != 0x1234u || rl1 != 0x2468u || rr1 != 0x091Au || rl15 != 0x091Au || rr15 != 0x2468u || rl16 != 0x2341u || rr16 != 0x4123u) KARSIS_TRAP(); }
    { uint32_t x32 = KARSIS_SECRET_BARRIER_U32(0x12345678u);
      uint32_t rl0 = (x32 << 0u) | (x32 >> ((32u - 0u) & 31u));
      uint32_t rr0 = (x32 >> 0u) | (x32 << ((32u - 0u) & 31u));
      uint32_t rl1 = (x32 << 1u) | (x32 >> 31u);
      uint32_t rr1 = (x32 >> 1u) | (x32 << 31u);
      uint32_t rl31 = (x32 << 31u) | (x32 >> 1u);
      uint32_t rr31 = (x32 >> 31u) | (x32 << 1u);
      uint32_t rl32 = (x32 << 4u) | (x32 >> 28u);
      uint32_t rr32 = (x32 >> 4u) | (x32 << 28u);
      if (rl0 != 0x12345678u || rr0 != 0x12345678u || rl1 != 0x2468ACF0u || rr1 != 0x091A2B3Cu || rl31 != 0x091A2B3Cu || rr31 != 0x2468ACF0u || rl32 != 0x23456781u || rr32 != 0x81234567u) KARSIS_TRAP(); }
    { uint64_t x64 = KARSIS_SECRET_BARRIER_U64(0x0123456789ABCDEFULL);
      uint64_t rl0 = (x64 << 0u) | (x64 >> ((64u - 0u) & 63u));
      uint64_t rr0 = (x64 >> 0u) | (x64 << ((64u - 0u) & 63u));
      uint64_t rl1 = (x64 << 1u) | (x64 >> 63u);
      uint64_t rr1 = (x64 >> 1u) | (x64 << 63u);
      uint64_t rl63 = (x64 << 63u) | (x64 >> 1u);
      uint64_t rr63 = (x64 >> 63u) | (x64 << 1u);
      uint64_t rl64 = (x64 << 8u) | (x64 >> 56u);
      uint64_t rr64 = (x64 >> 8u) | (x64 << 56u);
      if (rl0 != 0x0123456789ABCDEFULL || rr0 != 0x0123456789ABCDEFULL || rl1 != 0x02468ACF13579BDEULL || rr1 != 0x8091A2B3C4D5E6F7ULL || rl63 != 0x8091A2B3C4D5E6F7ULL || rr63 != 0x02468ACF13579BDEULL || rl64 != 0x23456789ABCDEF01ULL || rr64 != 0xEF0123456789ABCDULL) KARSIS_TRAP(); }
    { uint8_t bs = (uint8_t)KARSIS_SECRET_BARRIER_U32(0xFFu); uint8_t mask = (uint8_t)((1u << 5u) - 1u); if (((uint8_t)(bs & mask)) != 0x1Fu) KARSIS_TRAP(); }
    { uint8_t b0 = (uint8_t)((KARSIS_SECRET_BARRIER_U32(0x05u) >> 0u) & 1u); uint8_t b1 = (uint8_t)((KARSIS_SECRET_BARRIER_U32(0x05u) >> 1u) & 1u); uint8_t b2 = (uint8_t)((KARSIS_SECRET_BARRIER_U32(0x05u) >> 2u) & 1u); if (b0 != 1u || b1 != 0u || b2 != 1u) KARSIS_TRAP(); }
#if !defined(KARSIS_METAL)
    { static uint8_t karsis_st_a = 0, karsis_st_b = 0;
      karsis_st_a = 1; karsis_st_b = 2;
      KARSIS_CLEANUP_NODE_T *karsis_st_mark = KARSIS_CLEANUP_MARK();
      KARSIS_CLEANUP_NODE_T karsis_st_n1, karsis_st_n2;
      KARSIS_CLEANUP_NODE_INIT_WIPE(&karsis_st_n1, &karsis_st_a, sizeof(karsis_st_a));
      KARSIS_CLEANUP_NODE_INIT_WIPE(&karsis_st_n2, &karsis_st_b, sizeof(karsis_st_b));
      KARSIS_CLEANUP_PUSH(&karsis_st_n1);
      KARSIS_CLEANUP_PUSH(&karsis_st_n2);
      KARSIS_CLEANUP_TO(karsis_st_mark);
      if (karsis_st_a != 0 || karsis_st_b != 0) KARSIS_TRAP(); }
#endif
    { typedef struct { uint32_t data[4]; } karsis_st_arr4; karsis_st_arr4 a = {{ 1u, 2u, 3u, 4u }}; karsis_st_arr4 b = a; b.data[0] = 99u; if (a.data[0] != 1u || b.data[0] != 99u) KARSIS_TRAP(); }
}

