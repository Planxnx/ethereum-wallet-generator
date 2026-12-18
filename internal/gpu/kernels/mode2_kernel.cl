// Mode 2 (Private Key Only) OpenCL Kernels:
// 1. init_privkey_points: computes P_0 = k_0 * G per work-item using 8-bit windowed gTable.
// 2. search_privkey_batch: steps P + 0*G .. P + (steps-1)*G using Montgomery batch inversion (256 keys/inv),
//    hashes with Keccak-256, applies on-GPU vanity filter, and advances P -> P + 256*G.

#define MODE2_BATCH_STEPS 64

typedef struct {
    uint  work_item;
    uint  step_in_round;
} Mode2Hit;

__kernel void init_privkey_points(
    __global const uchar*        baseKeys,
    __global const affine_point* gTable,
    __global affine_point*       points,
    uint                         numItems
) {
    uint gid = get_global_id(0);
    if (gid >= numItems) {
        return;
    }

    uchar k[32];
    uint offset = gid * 32U;
    for (int i = 0; i < 32; i++) {
        k[i] = baseKeys[offset + (uint)i];
    }

    fe256 px, py;
    secp256k1_scalar_mul_g(k, gTable, &px, &py);

    affine_point out;
    out.x[0] = px.d[0]; out.x[1] = px.d[1]; out.x[2] = px.d[2]; out.x[3] = px.d[3];
    out.y[0] = py.d[0]; out.y[1] = py.d[1]; out.y[2] = py.d[2]; out.y[3] = py.d[3];
    points[gid] = out;
}

__kernel void search_privkey_batch(
    __global affine_point*       points,
    __global const affine_point* gTable,
    __constant const FilterConfig* filterCfg,
    __global Mode2Hit*           hits,
    __global volatile uint*      hitCount,
    uint                         maxHits,
    uint                         numItems,
    uint                         stepsCount,
    uint                         dryRun
) {
    uint gid = get_global_id(0);
    if (gid >= numItems) {
        return;
    }

    affine_point cur = points[gid];
    fe256 px, py;
    px.d[0] = cur.x[0]; px.d[1] = cur.x[1]; px.d[2] = cur.x[2]; px.d[3] = cur.x[3];
    py.d[0] = cur.y[0]; py.d[1] = cur.y[1]; py.d[2] = cur.y[2]; py.d[3] = cur.y[3];

    // Step 0: check current affine base point P directly (zero EC math).
    if (stepsCount > 0U) {
        uchar addr0[20];
        pubkey_to_eth_addr(px, py, addr0);
        if (matches_filter(addr0, filterCfg) && dryRun == 0U) {
            uint slot = atomic_inc(hitCount);
            if (slot < maxHits) {
                hits[slot].work_item = gid;
                hits[slot].step_in_round = 0U;
            }
        }
    }

    // Montgomery batch inversion for j = 0..63:
    // j = 0..62 -> G_j = (j+1)*G = gTable[j+1] (evaluates step j+1)
    // j = 63    -> G_63 = 64*G   = gTable[64]  (advances base point to P + 64*G)
    fe256 prod[MODE2_BATCH_STEPS];
    fe256 acc;
    acc.d[0] = 1UL; acc.d[1] = 0UL; acc.d[2] = 0UL; acc.d[3] = 0UL;

    for (int j = 0; j < MODE2_BATCH_STEPS; j++) {
        int tableIdx = j + 1;
        affine_point gp = gTable[tableIdx];
        fe256 gx;
        gx.d[0] = gp.x[0]; gx.d[1] = gp.x[1]; gx.d[2] = gp.x[2]; gx.d[3] = gp.x[3];

        fe256 dx = fe_sub(gx, px);
        if (fe_is_zero(dx)) {
            dx.d[0] = 1UL; dx.d[1] = 0UL; dx.d[2] = 0UL; dx.d[3] = 0UL;
        }
        acc = fe_mul(acc, dx);
        prod[j] = acc;
    }

    fe256 inv = fe_inv(acc);

    for (int j = MODE2_BATCH_STEPS - 1; j >= 0; j--) {
        int tableIdx = j + 1;
        affine_point gp = gTable[tableIdx];
        fe256 gx, gy;
        gx.d[0] = gp.x[0]; gx.d[1] = gp.x[1]; gx.d[2] = gp.x[2]; gx.d[3] = gp.x[3];
        gy.d[0] = gp.y[0]; gy.d[1] = gp.y[1]; gy.d[2] = gp.y[2]; gy.d[3] = gp.y[3];

        fe256 dx = fe_sub(gx, px);
        int zeroDx = fe_is_zero(dx);
        fe256 dxSafe = dx;
        if (zeroDx) {
            dxSafe.d[0] = 1UL; dxSafe.d[1] = 0UL; dxSafe.d[2] = 0UL; dxSafe.d[3] = 0UL;
        }

        fe256 invDx;
        if (j > 0) {
            invDx = fe_mul(inv, prod[j - 1]);
            inv = fe_mul(inv, dxSafe);
        } else {
            invDx = inv;
        }

        if (zeroDx) {
            continue;
        }

        fe256 dy     = fe_sub(gy, py);
        fe256 lambda = fe_mul(dy, invDx);
        fe256 qx     = fe_sub(fe_sub(fe_sqr(lambda), px), gx);
        fe256 qy     = fe_sub(fe_mul(lambda, fe_sub(px, qx)), py);

        if (j == MODE2_BATCH_STEPS - 1) {
            affine_point nextPt;
            nextPt.x[0] = qx.d[0]; nextPt.x[1] = qx.d[1]; nextPt.x[2] = qx.d[2]; nextPt.x[3] = qx.d[3];
            nextPt.y[0] = qy.d[0]; nextPt.y[1] = qy.d[1]; nextPt.y[2] = qy.d[2]; nextPt.y[3] = qy.d[3];
            points[gid] = nextPt;
        } else {
            uint step = (uint)(j + 1);
            if (step < stepsCount) {
                uchar addr[20];
                pubkey_to_eth_addr(qx, qy, addr);
                if (matches_filter(addr, filterCfg) && dryRun == 0U) {
                    uint slot = atomic_inc(hitCount);
                    if (slot < maxHits) {
                        hits[slot].work_item = gid;
                        hits[slot].step_in_round = step;
                    }
                }
            }
        }
    }
}
