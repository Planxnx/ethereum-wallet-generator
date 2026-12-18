// Mode 1 (BIP-39 Mnemonic + BIP-44 m/44'/60'/0'/0/0) OpenCL Kernel (OpenCL C 1.2)

// Extract 11-bit word index at position wordIdx from big-endian entropy+checksum bytes.
inline uint extract_11bit_index(const uchar buf[35], int wordIdx) {
    int bitPos  = wordIdx * 11;
    int bytePos = bitPos >> 3;
    int bitOff  = bitPos & 7;
    uint chunk = ((uint)buf[bytePos] << 16) | ((uint)buf[bytePos + 1] << 8) | (uint)buf[bytePos + 2];
    return (chunk >> (13 - bitOff)) & 0x7FFU;
}

inline void bip32_derive_hardened(
    uchar privKey[32],
    uchar chainCode[32],
    uint  index
) {
    uchar data[37];
    data[0] = 0x00;
    for (int i = 0; i < 32; i++) {
        data[1 + i] = privKey[i];
    }
    data[33] = (uchar)(index >> 24);
    data[34] = (uchar)(index >> 16);
    data[35] = (uchar)(index >> 8);
    data[36] = (uchar)(index);

    uchar I[64];
    hmac_sha512_bytes(chainCode, 32, data, 37, I);

    uchar il[32];
    for (int i = 0; i < 32; i++) {
        il[i] = I[i];
        chainCode[i] = I[32 + i];
    }
    scalar_add_n_be(il, privKey, privKey);
}

inline void bip32_derive_normal(
    uchar                        privKey[32],
    uchar                        chainCode[32],
    uint                         index,
    __global const affine_point* gTable
) {
    fe256 px, py;
    secp256k1_scalar_mul_g(privKey, gTable, &px, &py);

    uchar data[37];
    data[0] = ((py.d[0] & 1UL) == 0UL) ? 0x02 : 0x03;
    for (int i = 0; i < 4; i++) {
        ulong v = px.d[3 - i];
        int off = 1 + i * 8;
        data[off]     = (uchar)(v >> 56);
        data[off + 1] = (uchar)(v >> 48);
        data[off + 2] = (uchar)(v >> 40);
        data[off + 3] = (uchar)(v >> 32);
        data[off + 4] = (uchar)(v >> 24);
        data[off + 5] = (uchar)(v >> 16);
        data[off + 6] = (uchar)(v >> 8);
        data[off + 7] = (uchar)(v);
    }
    data[33] = (uchar)(index >> 24);
    data[34] = (uchar)(index >> 16);
    data[35] = (uchar)(index >> 8);
    data[36] = (uchar)(index);

    uchar I[64];
    hmac_sha512_bytes(chainCode, 32, data, 37, I);

    uchar il[32];
    for (int i = 0; i < 32; i++) {
        il[i] = I[i];
        chainCode[i] = I[32 + i];
    }
    scalar_add_n_be(il, privKey, privKey);
}

__kernel void search_mnemonic_batch(
    __global const uchar*          entropies,
    __constant const uchar*        wordlistChars,  // 2048 * 8 bytes (padded ASCII words)
    __constant const uchar*        wordlistLens,   // 2048 bytes (exact length 3..8)
    __global const affine_point*   gTable,
    __constant const FilterConfig* filterCfg,
    __global uint*                 hits,
    __global volatile uint*        hitCount,
    uint                           maxHits,
    uint                           numItems,
    uint                           entropyBytes,   // 16 (128-bit) or 32 (256-bit)
    uint                           dryRun
) {
    uint gid = get_global_id(0);
    if (gid >= numItems) {
        return;
    }

    uchar entBuf[35];
    for (int i = 0; i < 35; i++) {
        entBuf[i] = 0;
    }
    uint entOff = gid * entropyBytes;
    for (uint i = 0; i < entropyBytes; i++) {
        entBuf[i] = entropies[entOff + i];
    }
    entBuf[entropyBytes] = sha256_first_byte(entBuf, (int)entropyBytes);

    int numWords = (entropyBytes == 16U) ? 12 : 24;
    uchar mnemonic[256];
    int mLen = 0;

    for (int w = 0; w < numWords; w++) {
        if (w > 0) {
            mnemonic[mLen++] = ' ';
        }
        uint idx = extract_11bit_index(entBuf, w);
        uchar wLen = wordlistLens[idx];
        uint wBase = idx * 8U;
        for (uchar c = 0; c < wLen; c++) {
            mnemonic[mLen++] = wordlistChars[wBase + (uint)c];
        }
    }

    uchar salt[8] = { 'm','n','e','m','o','n','i','c' };
    uchar seed[64];
    pbkdf2_hmac_sha512_bip39(mnemonic, mLen, salt, 8, seed);

    // BIP-32 Master Key: HMAC-SHA512("Bitcoin seed", seed)
    uchar btcKey[12] = { 'B','i','t','c','o','i','n',' ','s','e','e','d' };
    uchar masterI[64];
    hmac_sha512_bytes(btcKey, 12, seed, 64, masterI);

    uchar privKey[32];
    uchar chainCode[32];
    for (int i = 0; i < 32; i++) {
        privKey[i]   = masterI[i];
        chainCode[i] = masterI[32 + i];
    }

    // BIP-44 Ethereum path: m/44'/60'/0'/0/0
    bip32_derive_hardened(privKey, chainCode, 0x8000002CU); // 44'
    bip32_derive_hardened(privKey, chainCode, 0x8000003CU); // 60'
    bip32_derive_hardened(privKey, chainCode, 0x80000000U); // 0'
    bip32_derive_normal(privKey, chainCode, 0U, gTable);    // 0
    bip32_derive_normal(privKey, chainCode, 0U, gTable);    // 0

    fe256 qx, qy;
    secp256k1_scalar_mul_g(privKey, gTable, &qx, &qy);

    uchar addr[20];
    pubkey_to_eth_addr(qx, qy, addr);

    if (matches_filter(addr, filterCfg) && dryRun == 0U) {
        uint slot = atomic_inc(hitCount);
        if (slot < maxHits) {
            hits[slot] = gid;
        }
    }
}
