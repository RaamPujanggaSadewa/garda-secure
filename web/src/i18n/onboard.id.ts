import type { onboardEn } from './onboard.en'

/** Panduan pengaturan bertahap (TAQ-36). */
export const onboardId: Record<keyof typeof onboardEn, string> = {
  'onb.title': 'Pengaturan terpandu',
  'onb.subtitle': 'Dari instalasi kosong sampai patroli uji coba pertama. Anda bisa berhenti di langkah mana pun dan melanjutkan nanti.',
  'onb.start': 'Mulai pengaturan terpandu',
  'onb.progress': '{done} dari {total} langkah selesai',
  'onb.next': 'Lanjutkan',
  'onb.checklist': 'Kembali ke daftar periksa',
  'onb.needSite': 'Buat lokasinya terlebih dahulu.',
  'onb.complete': 'Pengaturan selesai: patroli uji coba sudah masuk dari tablet.',
  'onb.completeHint': 'Berikutnya, tambahkan jadwal shift dan peringatan dari daftar periksa.',

  'onb.client.title': 'Perusahaan klien',
  'onb.client.body': 'Kelompokkan lokasi di bawah pelanggan yang Anda layani. Lewati jika Anda tidak melayani perusahaan klien terpisah.',
  'onb.client.pick': 'Perusahaan klien yang sudah ada',
  'onb.client.use': 'Pakai klien ini',
  'onb.client.name': 'Nama perusahaan klien baru',
  'onb.client.create': 'Buat klien',
  'onb.client.none': 'Lanjutkan tanpa perusahaan klien',
  'onb.client.chosen': 'Lokasi baru akan menjadi milik {name}.',
  'onb.client.chosenNone': 'Lokasi baru tidak memiliki perusahaan klien.',
  'onb.client.of': '{site} milik {name}.',
  'onb.client.ofNone': '{site} tidak memiliki perusahaan klien.',
  'onb.client.change': 'Ubah pilihan',

  'onb.site.title': 'Lokasi',
  'onb.site.body': 'Tempat yang dijaga. Untuk mengerjakan lokasi lain yang sudah ada, pilih di pemilih lokasi di atas.',
  'onb.site.create': 'Buat lokasi',
  'onb.site.current': 'Sedang menyiapkan {site}.',
  'onb.site.another': 'Siapkan lokasi baru',
  'onb.site.cancel': 'Tetap pakai {site}',

  'onb.route.title': 'Rute patroli',
  'onb.route.body': 'Beri nama setiap titik yang harus didatangi satpam. Satu atau dua titik cukup untuk uji coba.',
  'onb.route.create': 'Buat rute',
  'onb.route.row': '{name} · {n} titik',

  'onb.guard.title': 'Satpam dan PIN',
  'onb.guard.body': 'Tambahkan satu satpam dan buat PIN. Satpam membuka tablet dengan PIN itu.',
  'onb.guard.add': 'Tambah satpam',
  'onb.guard.ready': '{name} · PIN sudah dibuat',
  'onb.guard.noPin': '{name} · belum punya PIN',
  'onb.guard.setPin': 'Buat PIN',

  'onb.tablet.title': 'Tablet pos jaga',
  'onb.tablet.body': 'Buat akun tablet, masuk di tablet dengan akun itu, lalu setujui tabletnya di sini. Halaman ini memeriksanya setiap beberapa detik.',
  'onb.tablet.waiting': 'Belum ada tablet yang menunggu persetujuan.',
  'onb.tablet.ready': 'Disetujui untuk lokasi ini: {names}',

  'onb.qr.title': 'Cetak kode QR',
  'onb.qr.body': 'Cetak lembarnya, lalu tempel setiap kode di titik patrolinya.',
  'onb.qr.open': 'Kode QR — {name}',

  'onb.patrol.title': 'Patroli uji coba',
  'onb.patrol.body': 'Di tablet: buka dengan PIN satpam, mulai patroli, pindai kodenya, lalu selesaikan. Hasilnya muncul di sini dengan sendirinya.',
  'onb.patrol.waiting': 'Menunggu patroli dari tablet.',
  'onb.patrol.running': 'Patroli berjalan: {a} dari {n} titik sudah dipindai.',
  'onb.patrol.unfinished': 'Patroli terakhir tidak selesai. Mulai lagi di tablet.',
  'onb.patrol.done': '{guard} menyelesaikan {route}: {a} dari {n} titik dipindai.',
}
