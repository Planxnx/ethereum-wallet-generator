// On-GPU Ethereum vanity address filter (prefix, suffix, contains, strict) (OpenCL C 1.2)

#define MAX_CONTAINS_PATTERNS 16
#define MAX_PATTERN_LEN       42

typedef struct {
    uchar prefix[40];
    uchar suffix[40];
    uchar contains[MAX_CONTAINS_PATTERNS * MAX_PATTERN_LEN];
    uchar contains_lens[MAX_CONTAINS_PATTERNS];
    uint  prefix_len;
    uint  suffix_len;
    uint  contains_count;
    uint  strict;
} FilterConfig;

__constant uchar HEX_CHARS[16] = {
    '0','1','2','3','4','5','6','7','8','9','a','b','c','d','e','f'
};

inline uchar addr_nibble(const uchar addr[20], uint idx) {
    uchar b = addr[idx >> 1];
    return ((idx & 1U) == 0U) ? (b >> 4) : (b & 0x0FU);
}

inline int matches_filter(const uchar addr[20], __constant const FilterConfig* cfg) {
    uint pLen = cfg->prefix_len;
    for (uint i = 0; i < pLen; i++) {
        if (addr_nibble(addr, i) != cfg->prefix[i]) {
            return 0;
        }
    }

    uint sLen = cfg->suffix_len;
    if (sLen > 0U) {
        uint start = 40U - sLen;
        for (uint i = 0; i < sLen; i++) {
            if (addr_nibble(addr, start + i) != cfg->suffix[i]) {
                return 0;
            }
        }
    }

    uint cCount = cfg->contains_count;
    if (cCount == 0U) {
        return 1;
    }

    uchar hexAddr[42];
    hexAddr[0] = '0';
    hexAddr[1] = 'x';
    for (int i = 0; i < 20; i++) {
        hexAddr[2 + i * 2]     = HEX_CHARS[addr[i] >> 4];
        hexAddr[2 + i * 2 + 1] = HEX_CHARS[addr[i] & 0x0FU];
    }

    uint isStrict = cfg->strict;
    for (uint p = 0; p < cCount; p++) {
        uint patLen = (uint)cfg->contains_lens[p];
        uint base = p * MAX_PATTERN_LEN;
        int found = 0;
        if (patLen <= 42U) {
            uint limit = 42U - patLen;
            for (uint pos = 0; pos <= limit; pos++) {
                int eq = 1;
                for (uint k = 0; k < patLen; k++) {
                    if (hexAddr[pos + k] != cfg->contains[base + k]) {
                        eq = 0;
                        break;
                    }
                }
                if (eq) {
                    found = 1;
                    break;
                }
            }
        }

        if (isStrict) {
            if (!found) {
                return 0;
            }
        } else {
            if (found) {
                return 1;
            }
        }
    }

    return isStrict ? 1 : 0;
}
