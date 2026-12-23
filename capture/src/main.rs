// Captura o som de UM processo (e dos filhos dele) e escreve em stdout como
// PCM 16 bits, 44,1 kHz, estéreo. Usado pelo servidor pra mandar o som do Soloist pra TV.
//
//   capture.exe <pid>        captura o processo
//   capture.exe --devices    lista as saídas de som (id<TAB>nome<TAB>padrão)

use std::collections::VecDeque;
use std::io::Write;
use wasapi::*;

fn list_devices() -> Result<(), Box<dyn std::error::Error>> {
    let en = DeviceEnumerator::new()?;
    let default_id = en.get_default_device(Direction::Render).and_then(|d| d.get_id()).unwrap_or_default();
    let col = en.get_device_collection(Direction::Render)?;
    for i in 0..col.get_nbr_devices()? {
        let d = col.get_device_at_index(i)?;
        let id = d.get_id()?;
        let name = d.get_friendlyname().unwrap_or_default();
        println!("{}\t{}\t{}", id, name, if id == default_id { "padrao" } else { "" });
    }
    Ok(())
}

fn capture(pid: u32) -> Result<(), Box<dyn std::error::Error>> {
    let format = WaveFormat::new(16, 16, SampleType::Int, 44100, 2, None);
    let block = format.get_blockalign() as usize;
    let mut client = AudioClient::new_application_loopback_client(pid, true)?;
    client.initialize_client(&format, Direction::Capture, StreamMode::EventsShared { autoconvert: true, buffer_duration_hns: 0 }, None)?;
    let event = client.set_get_eventhandle()?;
    let cap = client.get_audiocaptureclient()?;
    let mut queue: VecDeque<u8> = VecDeque::with_capacity(block * 44100);
    let mut out = std::io::stdout().lock();
    client.start_stream()?;
    eprintln!("capturando pid {}", pid);
    loop {
        // sem áudio o evento não chega: só espera de novo (o servidor completa com silêncio)
        let _ = event.wait_for_event(1000);
        loop {
            let frames = cap.get_next_packet_size()?.unwrap_or(0);
            if frames == 0 { break; }
            queue.reserve(frames as usize * block);
            cap.read_from_device_to_deque(&mut queue)?;
        }
        if !queue.is_empty() {
            let (a, b) = queue.as_slices();
            out.write_all(a)?;
            out.write_all(b)?;
            out.flush()?;
            queue.clear();
        }
    }
}

fn main() {
    initialize_mta().ok().expect("COM");
    let arg = std::env::args().nth(1).unwrap_or_default();
    let res = if arg == "--devices" {
        list_devices()
    } else {
        match arg.parse::<u32>() {
            Ok(pid) => capture(pid),
            Err(_) => { eprintln!("uso: capture <pid> | --devices"); std::process::exit(2) }
        }
    };
    if let Err(e) = res {
        eprintln!("erro: {}", e);
        std::process::exit(1);
    }
}
