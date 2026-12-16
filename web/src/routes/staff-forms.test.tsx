import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ImportButton } from '../shared/ui/file-controls'
import { stubFetch } from '../test/fetch-stub'
import {fireEvent,render,screen,waitFor} from '@testing-library/react'
import {useState} from 'react'
import {expect,it,vi} from 'vitest'
import {BottomDialog} from '../shared/ui/dialog'
import {Field,TextInput} from '../shared/ui/form'

function Example(){
 const [open,setOpen]=useState(true)
 return <BottomDialog open={open} title="Edit" onOpenChange={setOpen}>
   <Field label="Name" error="Name is required">{(id,invalid)=><TextInput id={id} invalid={invalid}/>}</Field>
 </BottomDialog>
}
it('focuses the field, associates its error and protects work on dismissal',async()=>{

   render(<Example/>)
   const input=await screen.findByLabelText('Name')
   await waitFor(()=>expect(input).toHaveFocus())
   expect(input).toHaveAccessibleDescription('Name is required')
   expect(input).toHaveAttribute('aria-invalid','true')
   fireEvent.change(input,{target:{value:'Ada'}})
   fireEvent.click(screen.getByRole('button',{name:'Close'}))
   const cancel = await screen.findByRole('button',{name:'Cancel'})
   expect(cancel).toHaveFocus()
   fireEvent.click(cancel)
   expect(screen.getByLabelText('Name')).toHaveValue('Ada')
   fireEvent.keyDown(input,{key:'Escape'})
   fireEvent.click(await screen.findByText('Discard changes'))
   await waitFor(()=>expect(screen.queryByRole('dialog')).toBeNull())

})

it('does not apply a preview if the retry key cannot be saved', async () => {
  const { calls } = stubFetch(() => ({ status: 200, body: { digest: 'test', rows: [['wcode'], ['W000101']] } }))
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><ImportButton path="/imports/students" /></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Import'), {target: {files: [new File(['data'], 'test.xlsx')]}})
  expect(await screen.findByText('W000101')).toBeVisible()
  expect(screen.getByText(/business rules are checked on apply/)).toBeVisible()
  const save = vi.spyOn(Storage.prototype,'setItem').mockImplementation(() => {throw new Error('storage unavailable')})
  try {
    fireEvent.click(screen.getByText('Apply import'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Import not started')
    expect(calls.map(call => call.path)).toEqual(['/imports/students?preview=1'])
  } finally { save.mockRestore() }
})

it('keeps original row numbers when reviewing repeated and missing W-codes', async () => {
  const rows = [['wcode'], ['W000101'], [' w000101 '], [''], ['W000102']]
  const { calls } = stubFetch(() => ({ status: 200, body: { digest: 'test', rows } }))
  render(<QueryClientProvider client={new QueryClient()}><ImportButton path="/imports/enrollments" /></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Import'), {target: {files: [new File(['data'], 'test.xlsx')]}})
  fireEvent.click(await screen.findByText('Review flagged rows (2)'))
  expect(screen.getByText('Same W-code as row 2').closest('tr')).toHaveTextContent('3Same')
  expect(screen.getByText('Missing W-code').closest('tr')).toHaveTextContent('4Missing')
  expect(screen.queryByText('W000102')).toBeNull()
  fireEvent.click(screen.getByText('Show all rows'))
  expect(screen.getByText('W000102')).toBeVisible()
  expect(calls).toHaveLength(1)
})

it('prevents applying a template containing only headings', async () => {
  stubFetch(() => ({ status: 200, body: { digest: 'test', rows: [['wcode']] } }))
  render(<QueryClientProvider client={new QueryClient()}><ImportButton path="/imports/enrollments" /></QueryClientProvider>)
  fireEvent.change(screen.getByLabelText('Import'), {target: {files: [new File(['data'], 'empty.xlsx')]}})
  expect(await screen.findByRole('button', {name: 'Apply import'})).toBeDisabled()
  expect(screen.getByRole('alert')).toHaveTextContent('Only column headings')
})
