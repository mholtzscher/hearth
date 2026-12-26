#ifndef HEARTH_HAP_H
#define HEARTH_HAP_H
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif
/* 64-bit targets. new returns a linear opaque handle (0 failure). Only pass
   live handles; serialize operations per handle. Matching close joins and
   consumes even on error. Never reuse, forge or close twice.
   Buffers are borrowed for one call, valid, aligned, disjoint. Inputs UTF-8
   with byte lengths; NULL allowed only at zero length. Byte outputs: n=0
   queries required bytes, otherwise copy all if capacity suffices. Return
   exact byte count, no terminator, no partial copy. Numeric out: n=1 element.
   Unless documented, success 0. Negative errors: -1 argument, -2 state,
   -3 short buffer, -4 I/O, -5 HAP library, -6 discovery, -7 owner stopped,
   -8 panic (close only), -9 absent. HAP: -70402 communication, -70403 busy,
   -70405 write-only, -70408 timeout, -70409 missing, -70410 invalid. */

uint64_t hearth_hap_new(void);

/* Append interface names before start/open. Empty list uses daemon defaults. */
int64_t hearth_hap_interface(uint64_t h, const uint8_t *p, uint64_t n);

/* Append children to the most recent parent. Service flags: primary=1, hidden=2. */
int64_t hearth_hap_accessory(uint64_t h, uint64_t aid);
int64_t hearth_hap_service(uint64_t h, uint64_t iid, const uint8_t *code, uint64_t n, uint64_t flags);
int64_t hearth_hap_link(uint64_t h, uint64_t iid);

/* format 0..9: bool,u8,u16,u32,u64,i32,float,string,data,tlv8.
   Permission bits low to high: pr,pw,ev,aa,tw,hd,wr. max_len -1 absent, else u16.
   unit 0..8: none,C,F,percent,arc degrees,lux,s,ppm,micrograms per cubic meter. */
int64_t hearth_hap_property(uint64_t h, uint64_t iid, const uint8_t *code, uint64_t n, uint64_t format, uint64_t permissions, uint64_t unit, int64_t max_len);
int64_t hearth_hap_description(uint64_t h, const uint8_t *p, uint64_t n);

/* field 0..4: initial,min,max,step,append valid.
   All scalar inputs: tag 0 null, 1 bool (bits 0/1), 2 u64 (bits),
   3 signed (two's complement i64 bits, i32 range except callback replies),
   4 finite double f, 5 UTF-8 p,n. Pass zero for unused slots.
   Callback integers are signed; unsigned replies must fit i64. */
int64_t hearth_hap_attribute(uint64_t h, uint64_t field, uint64_t tag, uint64_t bits, double f, const uint8_t *p, uint64_t n);

/* Start once with storage directory, numeric socket address, name, eight ASCII
   PIN digits, setup ID. Automatically advertises. Close after any failure. */
int64_t hearth_hap_start(uint64_t h, const uint8_t *dir, uint64_t dn, const uint8_t *listen, uint64_t ln, const uint8_t *name, uint64_t nn, const uint8_t *pin, uint64_t pn, const uint8_t *setup, uint64_t sn);
int64_t hearth_hap_close(uint64_t h);

/* active and live return 0/1. controllers: 0 unpaired, positive paired, negative error. */
int64_t hearth_hap_active(uint64_t h);
int64_t hearth_hap_controllers(uint64_t h);
int64_t hearth_hap_configuration(uint64_t h);

/* device_id: six raw bytes. address: UTF-8 socket address including port. */
int64_t hearth_hap_device_id(uint64_t h, uint8_t *out, uint64_t n);
int64_t hearth_hap_address(uint64_t h, uint8_t *out, uint64_t n);

/* cached replaces snapshot (clears on error). publish returns 0 unchanged or 1 queued;
   button queues a distinct event 0..2, returns 1. Queue capacity 16; busy leaves cache intact. */
int64_t hearth_hap_cached(uint64_t h, uint64_t aid, uint64_t iid);
int64_t hearth_hap_publish(uint64_t h, uint64_t aid, uint64_t iid, uint64_t tag, uint64_t bits, double f, const uint8_t *p, uint64_t n);
/* Restore canonical state after a failed write. Returns 1 queued even if unchanged; rejects buttons. */
int64_t hearth_hap_restore(uint64_t h, uint64_t aid, uint64_t iid, uint64_t tag, uint64_t bits, double f, const uint8_t *p, uint64_t n);
int64_t hearth_hap_button(uint64_t h, uint64_t aid, uint64_t iid, uint64_t event);

/* Nonblocking take: 0 idle, 1 read, 2 write; busy while a live request remains.
   request fields 0 id, 1 aid, 2 iid. Check live before doing work. Reply once
   by id: reply for reads, written for writes, fail for either (HAP statuses
   above except -70405). Timeout consumes reply; never infer write rollback. */
int64_t hearth_hap_take(uint64_t h);
int64_t hearth_hap_request(uint64_t h, uint64_t field, uint64_t *out, uint64_t n);
int64_t hearth_hap_live(uint64_t h, uint64_t id);
int64_t hearth_hap_reply(uint64_t h, uint64_t id, uint64_t tag, uint64_t bits, double f, const uint8_t *p, uint64_t n);
int64_t hearth_hap_written(uint64_t h, uint64_t id);
int64_t hearth_hap_fail(uint64_t h, uint64_t id, int64_t status);

/* source 0 last cached snapshot, 1 current write. tag as above. bits for tags 1..3. */
int64_t hearth_hap_tag(uint64_t h, uint64_t source);
int64_t hearth_hap_bits(uint64_t h, uint64_t source, uint64_t *out, uint64_t n);
int64_t hearth_hap_float(uint64_t h, uint64_t source, double *out, uint64_t n);
int64_t hearth_hap_text(uint64_t h, uint64_t source, uint8_t *out, uint64_t n);

uint64_t hearth_mdns_new(void);
int64_t hearth_mdns_interface(uint64_t h, const uint8_t *p, uint64_t n);
int64_t hearth_mdns_open(uint64_t h);

/* Nonblocking ESPHome read replaces snapshot: 0 idle, 1 resolved, 2 removed.
   copy fields: 0 fullname (only field for removed), 1 instance, 2 six MAC bytes,
   3 raw api_encryption (-9 absent), 4 scoped address text. index zero except
   field 4: 0 <= index < count. Port and count require resolved. */
int64_t hearth_mdns_read(uint64_t h);
int64_t hearth_mdns_port(uint64_t h);
int64_t hearth_mdns_count(uint64_t h);
int64_t hearth_mdns_copy(uint64_t h, uint64_t field, uint64_t index, uint8_t *out, uint64_t n);
int64_t hearth_mdns_close(uint64_t h);
#ifdef __cplusplus
}
#endif
#endif
