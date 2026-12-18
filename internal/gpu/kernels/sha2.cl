// SHA-256, SHA-512, HMAC-SHA512, and PBKDF2-HMAC-SHA512 (OpenCL C 1.2)

__constant uint SHA256_K[64] = {
    0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U, 0x3956c25bU, 0x59f111f1U, 0x923f82a4U, 0xab1c5ed5U,
    0xd807aa98U, 0x12835b01U, 0x243185beU, 0x550c7dc3U, 0x72be5d74U, 0x80deb1feU, 0x9bdc06a7U, 0xc19bf174U,
    0xe49b69c1U, 0xefbe4786U, 0x0fc19dc6U, 0x240ca1ccU, 0x2de92c6fU, 0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU,
    0x983e5152U, 0xa831c66dU, 0xb00327c8U, 0xbf597fc7U, 0xc6e00bf3U, 0xd5a79147U, 0x06ca6351U, 0x14292967U,
    0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU, 0x53380d13U, 0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U,
    0xa2bfe8a1U, 0xa81a664bU, 0xc24b8b70U, 0xc76c51a3U, 0xd192e819U, 0xd6990624U, 0xf40e3585U, 0x106aa070U,
    0x19a4c116U, 0x1e376c08U, 0x2748774cU, 0x34b0bcb5U, 0x391c0cb3U, 0x4ed8aa4aU, 0x5b9cca4fU, 0x682e6ff3U,
    0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U, 0x90befffaU, 0xa4506cebU, 0xbef9a3f7U, 0xc67178f2U
};

__constant ulong SHA512_K[80] = {
    0x428a2f98d728ae22UL, 0x7137449123ef65cdUL, 0xb5c0fbcfec4d3b2fUL, 0xe9b5dba58189dbbcUL,
    0x3956c25bf348b538UL, 0x59f111f1b605d019UL, 0x923f82a4af194f9bUL, 0xab1c5ed5da6d8118UL,
    0xd807aa98a3030242UL, 0x12835b0145706fbeUL, 0x243185be4ee4b28cUL, 0x550c7dc3d5ffb4e2UL,
    0x72be5d74f27b896fUL, 0x80deb1fe3b1696b1UL, 0x9bdc06a725c71235UL, 0xc19bf174cf692694UL,
    0xe49b69c19ef14ad2UL, 0xefbe4786384f25e3UL, 0x0fc19dc68b8cd5b5UL, 0x240ca1cc77ac9c65UL,
    0x2de92c6f592b0275UL, 0x4a7484aa6ea6e483UL, 0x5cb0a9dcbd41fbd4UL, 0x76f988da831153b5UL,
    0x983e5152ee66dfabUL, 0xa831c66d2db43210UL, 0xb00327c898fb213fUL, 0xbf597fc7beef0ee4UL,
    0xc6e00bf33da88fc2UL, 0xd5a79147930aa725UL, 0x06ca6351e003826fUL, 0x142929670a0e6e70UL,
    0x27b70a8546d22ffcUL, 0x2e1b21385c26c926UL, 0x4d2c6dfc5ac42aedUL, 0x53380d139d95b3dfUL,
    0x650a73548baf63deUL, 0x766a0abb3c77b2a8UL, 0x81c2c92e47edaee6UL, 0x92722c851482353bUL,
    0xa2bfe8a14cf10364UL, 0xa81a664bbc423001UL, 0xc24b8b70d0f89791UL, 0xc76c51a30654be30UL,
    0xd192e819d6ef5218UL, 0xd69906245565a910UL, 0xf40e35855771202aUL, 0x106aa07032bbd1b8UL,
    0x19a4c116b8d2d0c8UL, 0x1e376c085141ab53UL, 0x2748774cdf8eeb99UL, 0x34b0bcb5e19b48a8UL,
    0x391c0cb3c5c95a63UL, 0x4ed8aa4ae3418acbUL, 0x5b9cca4f7763e373UL, 0x682e6ff3d6b2b8a3UL,
    0x748f82ee5defb2fcUL, 0x78a5636f43172f60UL, 0x84c87814a1f0ab72UL, 0x8cc702081a6439ecUL,
    0x90befffa23631e28UL, 0xa4506cebde82bde9UL, 0xbef9a3f7b2c67915UL, 0xc67178f2e372532bUL,
    0xca273eceea26619cUL, 0xd186b8c721c0c207UL, 0xeada7dd6cde0eb1eUL, 0xf57d4f7fee6ed178UL,
    0x06f067aa72176fbaUL, 0x0a637dc5a2c898a6UL, 0x113f9804bef90daeUL, 0x1b710b35131c471bUL,
    0x28db77f523047d84UL, 0x32caab7b40c72493UL, 0x3c9ebe0a15c9bebcUL, 0x431d67c49c100d4cUL,
    0x4cc5d4becb3e42b6UL, 0x597f299cfc657e2aUL, 0x5fcb6fab3ad6faecUL, 0x6c44198c4a475817UL
};

__constant ulong SHA512_IV[8] = {
    0x6a09e667f3bcc908UL, 0xbb67ae8584caa73bUL, 0x3c6ef372fe94f82bUL, 0xa54ff53a5f1d36f1UL,
    0x510e527fade682d1UL, 0x9b05688c2b3e6c1fUL, 0x1f83d9abfb41bd6bUL, 0x5be0cd19137e2179UL
};

#define ROTR32(x, n) rotate((x), (uint)(32 - (n)))
#define ROTR64(x, n) rotate((x), (ulong)(64 - (n)))

// Returns the first byte of SHA-256(entropy[0..entropyLen-1]) where entropyLen is 16 or 32.
inline uchar sha256_first_byte(const uchar* data, int len) {
    uint w[64];
    for (int i = 0; i < 16; i++) {
        w[i] = 0U;
    }
    for (int i = 0; i < len; i++) {
        w[i >> 2] |= ((uint)data[i]) << (24 - ((i & 3) << 3));
    }
    w[len >> 2] |= 0x80U << (24 - ((len & 3) << 3));
    w[15] = (uint)(len * 8);

    for (int i = 16; i < 64; i++) {
        uint s0 = ROTR32(w[i - 15], 7) ^ ROTR32(w[i - 15], 18) ^ (w[i - 15] >> 3);
        uint s1 = ROTR32(w[i - 2], 17) ^ ROTR32(w[i - 2], 19) ^ (w[i - 2] >> 10);
        w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }

    uint a = 0x6a09e667U, b = 0xbb67ae85U, c = 0x3c6ef372U, d = 0xa54ff53aU;
    uint e = 0x510e527fU, f = 0x9b05688cU, g = 0x1f83d9abU, h = 0x5be0cd19U;

    for (int i = 0; i < 64; i++) {
        uint S1 = ROTR32(e, 6) ^ ROTR32(e, 11) ^ ROTR32(e, 25);
        uint ch = (e & f) ^ ((~e) & g);
        uint temp1 = h + S1 + ch + SHA256_K[i] + w[i];
        uint S0 = ROTR32(a, 2) ^ ROTR32(a, 13) ^ ROTR32(a, 22);
        uint maj = (a & b) ^ (a & c) ^ (b & c);
        uint temp2 = S0 + maj;

        h = g; g = f; f = e; e = d + temp1;
        d = c; c = b; b = a; a = temp1 + temp2;
    }

    uint h0 = 0x6a09e667U + a;
    return (uchar)(h0 >> 24);
}

static void sha512_compress(ulong state[8], const ulong block[16]) {
    ulong w[16];
    for (int i = 0; i < 16; i++) {
        w[i] = block[i];
    }

    ulong a = state[0], b = state[1], c = state[2], d = state[3];
    ulong e = state[4], f = state[5], g = state[6], h = state[7];

    for (int i = 0; i < 80; i++) {
        ulong wi;
        if (i < 16) {
            wi = w[i];
        } else {
            ulong w15 = w[(i - 15) & 15];
            ulong w2  = w[(i - 2) & 15];
            ulong s0 = ROTR64(w15, 1) ^ ROTR64(w15, 8) ^ (w15 >> 7);
            ulong s1 = ROTR64(w2, 19) ^ ROTR64(w2, 61) ^ (w2 >> 6);
            wi = w[i & 15] + s0 + w[(i - 7) & 15] + s1;
            w[i & 15] = wi;
        }

        ulong S1 = ROTR64(e, 14) ^ ROTR64(e, 18) ^ ROTR64(e, 41);
        ulong ch = (e & f) ^ ((~e) & g);
        ulong temp1 = h + S1 + ch + SHA512_K[i] + wi;
        ulong S0 = ROTR64(a, 28) ^ ROTR64(a, 34) ^ ROTR64(a, 39);
        ulong maj = (a & b) ^ (a & c) ^ (b & c);
        ulong temp2 = S0 + maj;

        h = g; g = f; f = e; e = d + temp1;
        d = c; c = b; b = a; a = temp1 + temp2;
    }

    state[0] += a; state[1] += b; state[2] += c; state[3] += d;
    state[4] += e; state[5] += f; state[6] += g; state[7] += h;
}

inline void sha512_bytes_to_block(const uchar* data, int len, ulong block[16]) {
    for (int i = 0; i < 16; i++) {
        block[i] = 0UL;
    }
    for (int i = 0; i < len; i++) {
        block[i >> 3] |= ((ulong)data[i]) << (56 - ((i & 7) << 3));
    }
}

// Compute SHA-512 of arbitrary data (len <= 256 bytes, covers all 12/24-word mnemonics).
inline void sha512_short(const uchar* data, int len, ulong out[8]) {
    for (int i = 0; i < 8; i++) {
        out[i] = SHA512_IV[i];
    }

    int offset = 0;
    while (len - offset >= 128) {
        ulong blk[16];
        sha512_bytes_to_block(data + offset, 128, blk);
        sha512_compress(out, blk);
        offset += 128;
    }

    int rem = len - offset;
    ulong blk[16];
    sha512_bytes_to_block(data + offset, rem, blk);
    blk[rem >> 3] |= 0x80UL << (56 - ((rem & 7) << 3));

    if (rem >= 112) {
        sha512_compress(out, blk);
        for (int i = 0; i < 16; i++) {
            blk[i] = 0UL;
        }
    }
    blk[14] = 0UL;
    blk[15] = (ulong)(len * 8);
    sha512_compress(out, blk);
}

// Precompute HMAC-SHA512 ipad and opad midstates for key (len <= 256 bytes).
inline void hmac_sha512_prepare(const uchar* key, int keyLen, ulong ipadState[8], ulong opadState[8]) {
    ulong kblk[16];
    for (int i = 0; i < 16; i++) {
        kblk[i] = 0UL;
    }

    if (keyLen > 128) {
        ulong hashed[8];
        sha512_short(key, keyLen, hashed);
        for (int i = 0; i < 8; i++) {
            kblk[i] = hashed[i];
        }
    } else {
        sha512_bytes_to_block(key, keyLen, kblk);
    }

    ulong pad[16];
    for (int i = 0; i < 8; i++) {
        ipadState[i] = SHA512_IV[i];
        opadState[i] = SHA512_IV[i];
    }
    for (int i = 0; i < 16; i++) {
        pad[i] = kblk[i] ^ 0x3636363636363636UL;
    }
    sha512_compress(ipadState, pad);

    for (int i = 0; i < 16; i++) {
        pad[i] = kblk[i] ^ 0x5c5c5c5c5c5c5c5cUL;
    }
    sha512_compress(opadState, pad);
}

// HMAC-SHA512 for short message (msgLen <= 111 bytes) using precomputed ipad/opad states.
inline void hmac_sha512_precomp_short(
    const ulong ipadState[8],
    const ulong opadState[8],
    const uchar* msg,
    int msgLen,
    ulong out[8]
) {
    ulong inner[8];
    for (int i = 0; i < 8; i++) {
        inner[i] = ipadState[i];
    }

    ulong blk[16];
    sha512_bytes_to_block(msg, msgLen, blk);
    blk[msgLen >> 3] |= 0x80UL << (56 - ((msgLen & 7) << 3));
    blk[14] = 0UL;
    blk[15] = (ulong)((128 + msgLen) * 8);
    sha512_compress(inner, blk);

    for (int i = 0; i < 8; i++) {
        out[i] = opadState[i];
        blk[i] = inner[i];
    }
    blk[8]  = 0x8000000000000000UL;
    blk[9]  = 0UL; blk[10] = 0UL; blk[11] = 0UL;
    blk[12] = 0UL; blk[13] = 0UL; blk[14] = 0UL;
    blk[15] = 1536UL; // (128 + 64) * 8
    sha512_compress(out, blk);
}

// HMAC-SHA512 for key (<= 128 bytes) and msg (<= 111 bytes), output 64 bytes big-endian.
inline void hmac_sha512_bytes(const uchar* key, int keyLen, const uchar* msg, int msgLen, uchar outBytes[64]) {
    ulong ipadState[8], opadState[8], digest[8];
    hmac_sha512_prepare(key, keyLen, ipadState, opadState);
    hmac_sha512_precomp_short(ipadState, opadState, msg, msgLen, digest);
    for (int i = 0; i < 8; i++) {
        ulong v = digest[i];
        outBytes[i * 8]     = (uchar)(v >> 56);
        outBytes[i * 8 + 1] = (uchar)(v >> 48);
        outBytes[i * 8 + 2] = (uchar)(v >> 40);
        outBytes[i * 8 + 3] = (uchar)(v >> 32);
        outBytes[i * 8 + 4] = (uchar)(v >> 24);
        outBytes[i * 8 + 5] = (uchar)(v >> 16);
        outBytes[i * 8 + 6] = (uchar)(v >> 8);
        outBytes[i * 8 + 7] = (uchar)(v);
    }
}

// PBKDF2-HMAC-SHA512 with 2048 iterations, 64-byte seed output, using precomputed HMAC midstates.
// saltLen must be <= 107 bytes (e.g. "mnemonic" + passphrase).
inline void pbkdf2_hmac_sha512_bip39(
    const uchar* mnemonic,
    int mnemonicLen,
    const uchar* salt,
    int saltLen,
    uchar seedOut[64]
) {
    ulong ipadState[8], opadState[8];
    hmac_sha512_prepare(mnemonic, mnemonicLen, ipadState, opadState);

    // Iteration 1: salt || 0x00000001
    uchar saltBlock[112];
    for (int i = 0; i < saltLen; i++) {
        saltBlock[i] = salt[i];
    }
    saltBlock[saltLen]     = 0;
    saltBlock[saltLen + 1] = 0;
    saltBlock[saltLen + 2] = 0;
    saltBlock[saltLen + 3] = 1;

    ulong u[8], acc[8];
    hmac_sha512_precomp_short(ipadState, opadState, saltBlock, saltLen + 4, u);
    for (int i = 0; i < 8; i++) {
        acc[i] = u[i];
    }

    // Iterations 2..2048: reuse precomputed ipadState and opadState (2 compressions per round)
    ulong blk[16];
    blk[8]  = 0x8000000000000000UL;
    blk[9]  = 0UL; blk[10] = 0UL; blk[11] = 0UL;
    blk[12] = 0UL; blk[13] = 0UL; blk[14] = 0UL;
    blk[15] = 1536UL;

    for (int iter = 1; iter < 2048; iter++) {
        ulong inner[8];
        for (int i = 0; i < 8; i++) {
            inner[i] = ipadState[i];
            blk[i] = u[i];
        }
        sha512_compress(inner, blk);

        for (int i = 0; i < 8; i++) {
            u[i] = opadState[i];
            blk[i] = inner[i];
        }
        sha512_compress(u, blk);

        for (int i = 0; i < 8; i++) {
            acc[i] ^= u[i];
        }
    }

    for (int i = 0; i < 8; i++) {
        ulong v = acc[i];
        seedOut[i * 8]     = (uchar)(v >> 56);
        seedOut[i * 8 + 1] = (uchar)(v >> 48);
        seedOut[i * 8 + 2] = (uchar)(v >> 40);
        seedOut[i * 8 + 3] = (uchar)(v >> 32);
        seedOut[i * 8 + 4] = (uchar)(v >> 24);
        seedOut[i * 8 + 5] = (uchar)(v >> 16);
        seedOut[i * 8 + 6] = (uchar)(v >> 8);
        seedOut[i * 8 + 7] = (uchar)(v);
    }
}
