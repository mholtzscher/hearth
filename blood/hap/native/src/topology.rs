use crate::accessory::Accessory;
use md5::{Digest, Md5};
use serde_json::Value;

// Go configHash decodes into map[string]any, converting numbers to float64,
// deleting readings and sorting keys. Only public accessory metadata is hashed.
fn canonical(v: &Value, out: &mut String) {
    match v {
        Value::Object(map) => {
            out.push('{');
            let mut keys: Vec<_> = map.keys().filter(|k| {
                k.as_str() != "value"
                    && !(k.as_str() == "description" && map[*k] == "")
                    && !(k.as_str() == "maxLen" && map[*k] == 0)
            }).collect();
            keys.sort_unstable();
            for (index, key) in keys.into_iter().enumerate() {
                if index != 0 { out.push(','); }
                out.push_str(&serde_json::to_string(key).expect("JSON key"));
                out.push(':');
                canonical(&map[key], out);
            }
            out.push('}');
        }
        Value::Array(items) => {
            out.push('[');
            for (i, item) in items.iter().enumerate() {
                if i != 0 { out.push(','); }
                canonical(item, out);
            }
            out.push(']');
        }
        Value::Number(number) => {
            let n = number.as_f64().expect("finite descriptor number");
            let encoded = if n == 0.0 || (1e-6..1e21).contains(&n.abs()) {
                n.to_string()
            } else {
                let s = format!("{n:e}");
                if n.abs() >= 1e21 { s.replace('e', "e+") } else { s }
            };
            out.push_str(&encoded);
        }
        Value::String(_) => out.push_str(&v.to_string()
            .replace('&', "\\u0026").replace('<', "\\u003c").replace('>', "\\u003e")
            .replace('\u{2028}', "\\u2028").replace('\u{2029}', "\\u2029")),
        _ => out.push_str(&v.to_string()),
    }
}

pub(crate) fn digest(accessories: &[Accessory]) -> serde_json::Result<[u8; 16]> {
    let mut out = String::from("{\"accessories\":");
    canonical(&serde_json::to_value(accessories)?, &mut out);
    out.push('}');
    Ok(Md5::digest(out.as_bytes()).into())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::descriptors::{Format, Perm, Property, Scalar, Service};

    #[test]
    fn legacy_public_vector_ignores_readings() {
        let (a, cache) = Accessory::new(1, vec![Service {
            iid: 2, code: "8A".into(), primary: true,
            properties: vec![Property {
                iid: 3, code: "11".into(), format: Format::Float,
                perms: vec![Perm::PairedRead, Perm::Events],
                description: Some("A&B".into()), min: Some(Scalar::Float(-40.0)),
                step: Some(Scalar::Float(0.1)), value: Some(Scalar::Float(19.0)),
                ..Default::default()
            }], ..Default::default()
        }]).unwrap();
        let legacy = br#"{"accessories":[{"aid":1,"services":[{"characteristics":[{"description":"A\u0026B","format":"float","iid":3,"minStep":0.1,"minValue":-40,"perms":["pr","ev"],"type":"11"}],"iid":2,"primary":true,"type":"8A"}]}]}"#;
        let expected: [u8; 16] = Md5::digest(legacy).into();
        let accessories = [a];
        assert_eq!(digest(&accessories).unwrap(), expected);
        cache.update(1, 3, None).unwrap();
        assert_eq!(digest(&accessories).unwrap(), expected);
    }
}
