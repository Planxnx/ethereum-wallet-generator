// secp256k1 field arithmetic, curve order arithmetic, and EC point operations (OpenCL C 1.2)

#define SECP256K1_P0 0xFFFFFFFEFFFFFC2FUL
#define SECP256K1_C  0x1000003D1UL

#define SECP256K1_N0 0xBFD25E8CD0364141UL
#define SECP256K1_N1 0xBAAEDCE6AF48A03BUL
#define SECP256K1_N2 0xFFFFFFFFFFFFFFFEUL
#define SECP256K1_N3 0xFFFFFFFFFFFFFFFFUL

#define SECP256K1_NC0 0x402DA1732FC9BEBFUL
#define SECP256K1_NC1 0x4551231950B75FC4UL
#define SECP256K1_NC2 0x0000000000000001UL

typedef struct {
    ulong d[4];
} fe256;

typedef struct {
    ulong x[4];
    ulong y[4];
} affine_point;

typedef struct {
    fe256 x;
    fe256 y;
    fe256 z;
    int infinity;
} jacobian_point;

inline int fe_is_zero(fe256 a) {
    return (a.d[0] | a.d[1] | a.d[2] | a.d[3]) == 0UL;
}

inline int fe_gte_p(fe256 a) {
    return (a.d[3] == 0xFFFFFFFFFFFFFFFFUL) &&
           (a.d[2] == 0xFFFFFFFFFFFFFFFFUL) &&
           (a.d[1] == 0xFFFFFFFFFFFFFFFFUL) &&
           (a.d[0] >= SECP256K1_P0);
}

inline fe256 fe_add_c(fe256 a) {
    fe256 r;
    ulong s0 = a.d[0] + SECP256K1_C;
    ulong c  = (s0 < a.d[0]) ? 1UL : 0UL;
    ulong s1 = a.d[1] + c;
    c        = (s1 < a.d[1]) ? 1UL : 0UL;
    ulong s2 = a.d[2] + c;
    c        = (s2 < a.d[2]) ? 1UL : 0UL;
    ulong s3 = a.d[3] + c;
    r.d[0] = s0; r.d[1] = s1; r.d[2] = s2; r.d[3] = s3;
    return r;
}

inline fe256 fe_sub_c(fe256 a) {
    fe256 r;
    ulong s0 = a.d[0] - SECP256K1_C;
    ulong b  = (a.d[0] < SECP256K1_C) ? 1UL : 0UL;
    ulong s1 = a.d[1] - b;
    b        = (a.d[1] < b) ? 1UL : 0UL;
    ulong s2 = a.d[2] - b;
    b        = (a.d[2] < b) ? 1UL : 0UL;
    ulong s3 = a.d[3] - b;
    r.d[0] = s0; r.d[1] = s1; r.d[2] = s2; r.d[3] = s3;
    return r;
}

inline fe256 fe_add(fe256 a, fe256 b) {
    fe256 r;
    ulong s0 = a.d[0] + b.d[0];
    ulong c  = (s0 < a.d[0]) ? 1UL : 0UL;

    ulong t1 = a.d[1] + b.d[1];
    ulong c1 = (t1 < a.d[1]) ? 1UL : 0UL;
    ulong s1 = t1 + c;
    c        = c1 + ((s1 < t1) ? 1UL : 0UL);

    ulong t2 = a.d[2] + b.d[2];
    ulong c2 = (t2 < a.d[2]) ? 1UL : 0UL;
    ulong s2 = t2 + c;
    c        = c2 + ((s2 < t2) ? 1UL : 0UL);

    ulong t3 = a.d[3] + b.d[3];
    ulong c3 = (t3 < a.d[3]) ? 1UL : 0UL;
    ulong s3 = t3 + c;
    c        = c3 + ((s3 < t3) ? 1UL : 0UL);

    r.d[0] = s0; r.d[1] = s1; r.d[2] = s2; r.d[3] = s3;
    if (c != 0UL || fe_gte_p(r)) {
        r = fe_add_c(r);
    }
    return r;
}

inline fe256 fe_sub(fe256 a, fe256 b) {
    fe256 r;
    ulong s0 = a.d[0] - b.d[0];
    ulong bw = (a.d[0] < b.d[0]) ? 1UL : 0UL;

    ulong t1 = a.d[1] - b.d[1];
    ulong b1 = (a.d[1] < b.d[1]) ? 1UL : 0UL;
    ulong s1 = t1 - bw;
    bw       = b1 + ((t1 < bw) ? 1UL : 0UL);

    ulong t2 = a.d[2] - b.d[2];
    ulong b2 = (a.d[2] < b.d[2]) ? 1UL : 0UL;
    ulong s2 = t2 - bw;
    bw       = b2 + ((t2 < bw) ? 1UL : 0UL);

    ulong t3 = a.d[3] - b.d[3];
    ulong b3 = (a.d[3] < b.d[3]) ? 1UL : 0UL;
    ulong s3 = t3 - bw;
    bw       = b3 + ((t3 < bw) ? 1UL : 0UL);

    r.d[0] = s0; r.d[1] = s1; r.d[2] = s2; r.d[3] = s3;
    if (bw != 0UL) {
        r = fe_sub_c(r);
    }
    return r;
}

static fe256 fe_mul(fe256 a, fe256 b) {
    ulong t[8];
    t[0] = 0UL; t[1] = 0UL; t[2] = 0UL; t[3] = 0UL;
    t[4] = 0UL; t[5] = 0UL; t[6] = 0UL; t[7] = 0UL;

    for (int i = 0; i < 4; i++) {
        ulong carry = 0UL;
        ulong ai = a.d[i];
        for (int j = 0; j < 4; j++) {
            ulong bj = b.d[j];
            ulong lo = ai * bj;
            ulong hi = mul_hi(ai, bj);
            ulong s1 = t[i + j] + lo;
            ulong c1 = (s1 < lo) ? 1UL : 0UL;
            ulong s2 = s1 + carry;
            ulong c2 = (s2 < carry) ? 1UL : 0UL;
            t[i + j] = s2;
            carry = hi + c1 + c2;
        }
        t[i + 4] = carry;
    }

    ulong r[4];
    ulong carry = 0UL;
    for (int i = 0; i < 4; i++) {
        ulong hiword = t[i + 4];
        ulong lo = hiword * SECP256K1_C;
        ulong hi = mul_hi(hiword, SECP256K1_C);
        ulong s1 = t[i] + lo;
        ulong c1 = (s1 < lo) ? 1UL : 0UL;
        ulong s2 = s1 + carry;
        ulong c2 = (s2 < carry) ? 1UL : 0UL;
        r[i] = s2;
        carry = hi + c1 + c2;
    }

    ulong q_lo = carry * SECP256K1_C;
    ulong q_hi = mul_hi(carry, SECP256K1_C);

    ulong s0 = r[0] + q_lo;
    ulong c  = (s0 < q_lo) ? 1UL : 0UL;
    r[0] = s0;

    ulong u1 = r[1] + q_hi;
    ulong c1 = (u1 < q_hi) ? 1UL : 0UL;
    ulong s1 = u1 + c;
    c        = c1 + ((s1 < c) ? 1UL : 0UL);
    r[1] = s1;

    ulong s2 = r[2] + c;
    c        = (s2 < c) ? 1UL : 0UL;
    r[2] = s2;

    ulong s3 = r[3] + c;
    ulong ov = (s3 < c) ? 1UL : 0UL;
    r[3] = s3;

    fe256 out;
    out.d[0] = r[0]; out.d[1] = r[1]; out.d[2] = r[2]; out.d[3] = r[3];
    if (ov != 0UL || fe_gte_p(out)) {
        out = fe_add_c(out);
    }
    return out;
}

static fe256 fe_sqr(fe256 a) {
    return fe_mul(a, a);
}

static fe256 fe_sqr_n(fe256 a, int n) {
    #pragma unroll 1
    for (int i = 0; i < n; i++) {
        a = fe_sqr(a);
    }
    return a;
}

// Compute a^(p-2) mod p using the standard secp256k1 addition chain.
static fe256 fe_inv(fe256 a) {
    fe256 x2   = fe_mul(fe_sqr(a), a);
    fe256 x3   = fe_mul(fe_sqr(x2), a);
    fe256 x6   = fe_mul(fe_sqr_n(x3, 3), x3);
    fe256 x9   = fe_mul(fe_sqr_n(x6, 3), x3);
    fe256 x11  = fe_mul(fe_sqr_n(x9, 2), x2);
    fe256 x22  = fe_mul(fe_sqr_n(x11, 11), x11);
    fe256 x44  = fe_mul(fe_sqr_n(x22, 22), x22);
    fe256 x88  = fe_mul(fe_sqr_n(x44, 44), x44);
    fe256 x176 = fe_mul(fe_sqr_n(x88, 88), x88);
    fe256 x220 = fe_mul(fe_sqr_n(x176, 44), x44);
    fe256 x223 = fe_mul(fe_sqr_n(x220, 3), x3);

    fe256 t = fe_mul(fe_sqr_n(x223, 23), x22);
    t = fe_mul(fe_sqr_n(t, 5), a);
    t = fe_mul(fe_sqr_n(t, 3), x2);
    t = fe_mul(fe_sqr_n(t, 2), a);
    return t;
}

inline jacobian_point point_double(jacobian_point p) {
    if (p.infinity || fe_is_zero(p.y)) {
        jacobian_point inf;
        inf.infinity = 1;
        return inf;
    }

    fe256 xx   = fe_sqr(p.x);
    fe256 yy   = fe_sqr(p.y);
    fe256 yyyy = fe_sqr(yy);

    // S = 4 * X * Y^2
    fe256 s = fe_mul(p.x, yy);
    s = fe_add(s, s);
    s = fe_add(s, s);

    // M = 3 * X^2
    fe256 m = fe_add(fe_add(xx, xx), xx);

    // X3 = M^2 - 2*S
    fe256 x3 = fe_sub(fe_sqr(m), fe_add(s, s));

    // Y3 = M*(S - X3) - 8*Y^4
    fe256 y8 = fe_add(yyyy, yyyy);
    y8 = fe_add(y8, y8);
    y8 = fe_add(y8, y8);
    fe256 y3 = fe_sub(fe_mul(m, fe_sub(s, x3)), y8);

    // Z3 = 2 * Y * Z
    fe256 z3 = fe_mul(p.y, p.z);
    z3 = fe_add(z3, z3);

    jacobian_point r;
    r.x = x3; r.y = y3; r.z = z3; r.infinity = 0;
    return r;
}

inline jacobian_point point_add_mixed(jacobian_point p, fe256 qx, fe256 qy) {
    if (p.infinity) {
        jacobian_point r;
        r.x = qx;
        r.y = qy;
        r.z.d[0] = 1UL; r.z.d[1] = 0UL; r.z.d[2] = 0UL; r.z.d[3] = 0UL;
        r.infinity = 0;
        return r;
    }

    fe256 z1z1 = fe_sqr(p.z);
    fe256 u2   = fe_mul(qx, z1z1);
    fe256 s2   = fe_mul(qy, fe_mul(p.z, z1z1));

    fe256 h = fe_sub(u2, p.x);
    fe256 r = fe_sub(s2, p.y);

    if (fe_is_zero(h)) {
        if (fe_is_zero(r)) {
            return point_double(p);
        }
        jacobian_point inf;
        inf.infinity = 1;
        return inf;
    }

    fe256 hh  = fe_sqr(h);
    fe256 hhh = fe_mul(h, hh);
    fe256 v   = fe_mul(p.x, hh);

    fe256 x3 = fe_sub(fe_sub(fe_sqr(r), hhh), fe_add(v, v));
    fe256 y3 = fe_sub(fe_mul(r, fe_sub(v, x3)), fe_mul(p.y, hhh));
    fe256 z3 = fe_mul(p.z, h);

    jacobian_point out;
    out.x = x3; out.y = y3; out.z = z3; out.infinity = 0;
    return out;
}

// Scalar multiplication k * G using precomputed 8-bit windowed table gTable[32 * 256].
// Scalar k is 32 bytes big-endian.
static void secp256k1_scalar_mul_g(
    const uchar k[32],
    __global const affine_point* gTable,
    fe256* outX,
    fe256* outY
) {
    jacobian_point acc;
    acc.infinity = 1;

    for (int w = 0; w < 32; w++) {
        uint b = (uint)k[31 - w];
        if (b != 0U) {
            affine_point pt = gTable[w * 256 + (int)b];
            fe256 qx, qy;
            qx.d[0] = pt.x[0]; qx.d[1] = pt.x[1]; qx.d[2] = pt.x[2]; qx.d[3] = pt.x[3];
            qy.d[0] = pt.y[0]; qy.d[1] = pt.y[1]; qy.d[2] = pt.y[2]; qy.d[3] = pt.y[3];
            acc = point_add_mixed(acc, qx, qy);
        }
    }

    fe256 zinv  = fe_inv(acc.z);
    fe256 zinv2 = fe_sqr(zinv);
    fe256 zinv3 = fe_mul(zinv2, zinv);
    *outX = fe_mul(acc.x, zinv2);
    *outY = fe_mul(acc.y, zinv3);
}

inline int scalar_gte_n(ulong d0, ulong d1, ulong d2, ulong d3) {
    if (d3 != SECP256K1_N3) return d3 > SECP256K1_N3;
    if (d2 != SECP256K1_N2) return d2 > SECP256K1_N2;
    if (d1 != SECP256K1_N1) return d1 > SECP256K1_N1;
    return d0 >= SECP256K1_N0;
}

// Big-endian 32-byte scalar addition modulo curve order n: out = (a + b) mod n.
inline void scalar_add_n_be(const uchar a[32], const uchar b[32], uchar out[32]) {
    ulong ad[4], bd[4];
    for (int i = 0; i < 4; i++) {
        int off = (3 - i) * 8;
        ad[i] = ((ulong)a[off] << 56) | ((ulong)a[off + 1] << 48) | ((ulong)a[off + 2] << 40) | ((ulong)a[off + 3] << 32) |
                ((ulong)a[off + 4] << 24) | ((ulong)a[off + 5] << 16) | ((ulong)a[off + 6] << 8)  | ((ulong)a[off + 7]);
        bd[i] = ((ulong)b[off] << 56) | ((ulong)b[off + 1] << 48) | ((ulong)b[off + 2] << 40) | ((ulong)b[off + 3] << 32) |
                ((ulong)b[off + 4] << 24) | ((ulong)b[off + 5] << 16) | ((ulong)b[off + 6] << 8)  | ((ulong)b[off + 7]);
    }

    ulong s0 = ad[0] + bd[0];
    ulong c  = (s0 < ad[0]) ? 1UL : 0UL;

    ulong t1 = ad[1] + bd[1];
    ulong c1 = (t1 < ad[1]) ? 1UL : 0UL;
    ulong s1 = t1 + c;
    c        = c1 + ((s1 < t1) ? 1UL : 0UL);

    ulong t2 = ad[2] + bd[2];
    ulong c2 = (t2 < ad[2]) ? 1UL : 0UL;
    ulong s2 = t2 + c;
    c        = c2 + ((s2 < t2) ? 1UL : 0UL);

    ulong t3 = ad[3] + bd[3];
    ulong c3 = (t3 < ad[3]) ? 1UL : 0UL;
    ulong s3 = t3 + c;
    c        = c3 + ((s3 < t3) ? 1UL : 0UL);

    if (c != 0UL || scalar_gte_n(s0, s1, s2, s3)) {
        ulong r0 = s0 + SECP256K1_NC0;
        ulong rc = (r0 < s0) ? 1UL : 0UL;

        ulong u1 = s1 + SECP256K1_NC1;
        ulong rc1 = (u1 < s1) ? 1UL : 0UL;
        ulong r1 = u1 + rc;
        rc       = rc1 + ((r1 < u1) ? 1UL : 0UL);

        ulong u2 = s2 + SECP256K1_NC2;
        ulong rc2 = (u2 < s2) ? 1UL : 0UL;
        ulong r2 = u2 + rc;
        rc       = rc2 + ((r2 < u2) ? 1UL : 0UL);

        ulong r3 = s3 + rc;

        s0 = r0; s1 = r1; s2 = r2; s3 = r3;
    }

    ulong res[4] = { s0, s1, s2, s3 };
    for (int i = 0; i < 4; i++) {
        int off = (3 - i) * 8;
        ulong v = res[i];
        out[off]     = (uchar)(v >> 56);
        out[off + 1] = (uchar)(v >> 48);
        out[off + 2] = (uchar)(v >> 40);
        out[off + 3] = (uchar)(v >> 32);
        out[off + 4] = (uchar)(v >> 24);
        out[off + 5] = (uchar)(v >> 16);
        out[off + 6] = (uchar)(v >> 8);
        out[off + 7] = (uchar)(v);
    }
}
