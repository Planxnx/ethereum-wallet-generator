// Ethereum Keccak-256 (original Keccak padding 0x01) for 64-byte uncompressed public keys (OpenCL C 1.2)

__constant ulong KECCAK_RC[24] = {
    0x0000000000000001UL, 0x0000000000008082UL, 0x800000000000808aUL, 0x8000000080008000UL,
    0x000000000000808bUL, 0x0000000080000001UL, 0x8000000080008081UL, 0x8000000000008009UL,
    0x000000000000008aUL, 0x0000000000000088UL, 0x0000000080008009UL, 0x000000008000000aUL,
    0x000000008000808bUL, 0x800000000000008bUL, 0x8000000000008089UL, 0x8000000000008003UL,
    0x8000000000008002UL, 0x8000000000000080UL, 0x000000000000800aUL, 0x800000008000000aUL,
    0x8000000080008081UL, 0x8000000000008080UL, 0x0000000080000001UL, 0x8000000080008008UL
};

inline ulong bswap64_cl(ulong v) {
    return ((v & 0x00000000000000FFUL) << 56) |
           ((v & 0x000000000000FF00UL) << 40) |
           ((v & 0x0000000000FF0000UL) << 24) |
           ((v & 0x00000000FF000000UL) << 8)  |
           ((v & 0x000000FF00000000UL) >> 8)  |
           ((v & 0x0000FF0000000000UL) >> 24) |
           ((v & 0x00FF000000000000UL) >> 40) |
           ((v & 0xFF00000000000000UL) >> 56);
}

static void keccak_f1600(ulong st[25]) {
    ulong b[25];
    ulong c[5], d[5];

    for (int round = 0; round < 24; round++) {
        // Theta
        c[0] = st[0] ^ st[5] ^ st[10] ^ st[15] ^ st[20];
        c[1] = st[1] ^ st[6] ^ st[11] ^ st[16] ^ st[21];
        c[2] = st[2] ^ st[7] ^ st[12] ^ st[17] ^ st[22];
        c[3] = st[3] ^ st[8] ^ st[13] ^ st[18] ^ st[23];
        c[4] = st[4] ^ st[9] ^ st[14] ^ st[19] ^ st[24];

        d[0] = c[4] ^ rotate(c[1], 1UL);
        d[1] = c[0] ^ rotate(c[2], 1UL);
        d[2] = c[1] ^ rotate(c[3], 1UL);
        d[3] = c[2] ^ rotate(c[4], 1UL);
        d[4] = c[3] ^ rotate(c[0], 1UL);

        for (int i = 0; i < 25; i += 5) {
            st[i]     ^= d[0];
            st[i + 1] ^= d[1];
            st[i + 2] ^= d[2];
            st[i + 3] ^= d[3];
            st[i + 4] ^= d[4];
        }

        // Rho + Pi
        b[0]  = st[0];
        b[10] = rotate(st[1],  1UL);
        b[20] = rotate(st[2],  62UL);
        b[5]  = rotate(st[3],  28UL);
        b[15] = rotate(st[4],  27UL);

        b[16] = rotate(st[5],  36UL);
        b[1]  = rotate(st[6],  44UL);
        b[11] = rotate(st[7],  6UL);
        b[21] = rotate(st[8],  55UL);
        b[6]  = rotate(st[9],  20UL);

        b[7]  = rotate(st[10], 3UL);
        b[17] = rotate(st[11], 10UL);
        b[2]  = rotate(st[12], 43UL);
        b[12] = rotate(st[13], 25UL);
        b[22] = rotate(st[14], 39UL);

        b[23] = rotate(st[15], 41UL);
        b[8]  = rotate(st[16], 45UL);
        b[18] = rotate(st[17], 15UL);
        b[3]  = rotate(st[18], 21UL);
        b[13] = rotate(st[19], 8UL);

        b[14] = rotate(st[20], 18UL);
        b[24] = rotate(st[21], 2UL);
        b[9]  = rotate(st[22], 61UL);
        b[19] = rotate(st[23], 56UL);
        b[4]  = rotate(st[24], 14UL);

        // Chi
        for (int i = 0; i < 25; i += 5) {
            st[i]     = b[i]     ^ ((~b[i + 1]) & b[i + 2]);
            st[i + 1] = b[i + 1] ^ ((~b[i + 2]) & b[i + 3]);
            st[i + 2] = b[i + 2] ^ ((~b[i + 3]) & b[i + 4]);
            st[i + 3] = b[i + 3] ^ ((~b[i + 4]) & b[i]);
            st[i + 4] = b[i + 4] ^ ((~b[i])     & b[i + 1]);
        }

        // Iota
        st[0] ^= KECCAK_RC[round];
    }
}

// Computes the 20-byte Ethereum address from uncompressed affine public key (qx, qy).
inline void pubkey_to_eth_addr(fe256 qx, fe256 qy, uchar addr[20]) {
    ulong st[25];
    st[0] = bswap64_cl(qx.d[3]);
    st[1] = bswap64_cl(qx.d[2]);
    st[2] = bswap64_cl(qx.d[1]);
    st[3] = bswap64_cl(qx.d[0]);
    st[4] = bswap64_cl(qy.d[3]);
    st[5] = bswap64_cl(qy.d[2]);
    st[6] = bswap64_cl(qy.d[1]);
    st[7] = bswap64_cl(qy.d[0]);
    st[8] = 0x0000000000000001UL;
    for (int i = 9; i < 16; i++) {
        st[i] = 0UL;
    }
    st[16] = 0x8000000000000000UL;
    for (int i = 17; i < 25; i++) {
        st[i] = 0UL;
    }

    keccak_f1600(st);

    ulong s1 = st[1];
    ulong s2 = st[2];
    ulong s3 = st[3];

    addr[0]  = (uchar)(s1 >> 32);
    addr[1]  = (uchar)(s1 >> 40);
    addr[2]  = (uchar)(s1 >> 48);
    addr[3]  = (uchar)(s1 >> 56);

    addr[4]  = (uchar)(s2);
    addr[5]  = (uchar)(s2 >> 8);
    addr[6]  = (uchar)(s2 >> 16);
    addr[7]  = (uchar)(s2 >> 24);
    addr[8]  = (uchar)(s2 >> 32);
    addr[9]  = (uchar)(s2 >> 40);
    addr[10] = (uchar)(s2 >> 48);
    addr[11] = (uchar)(s2 >> 56);

    addr[12] = (uchar)(s3);
    addr[13] = (uchar)(s3 >> 8);
    addr[14] = (uchar)(s3 >> 16);
    addr[15] = (uchar)(s3 >> 24);
    addr[16] = (uchar)(s3 >> 32);
    addr[17] = (uchar)(s3 >> 40);
    addr[18] = (uchar)(s3 >> 48);
    addr[19] = (uchar)(s3 >> 56);
}
